package kube

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	api "k8s.io/client-go/tools/clientcmd/api"
)

const (
	Available              = "available"
	Authentication         = "authentication failed"
	Forbidden              = "permission denied"
	TLSError               = "TLS error"
	Network                = "network unavailable"
	Timeout                = "timeout"
	Invalid                = "invalid config"
	ExternalAuth           = "external authentication required"
	Unverified             = "identity unverified"
	UnsupportedReview      = "identity review API unavailable"
	InvalidReviewResponse  = "invalid identity review response"
	ReviewServerError      = "identity review server error"
	UnexpectedReviewStatus = "unexpected identity review HTTP status"
)

type ReviewAttempt struct {
	Version    string
	HTTPStatus int // 没有收到 HTTP 响应时为 0。
}

type Result struct {
	Status, Version string
	ReviewAttempts  []ReviewAttempt
}

type Prober interface {
	Probe(context.Context, *api.Config, time.Duration) Result
}

type prober struct{}

func NewProber() Prober { return prober{} }

// Probe 分别读取版本和检查当前身份。SelfSubjectReview 不持久化资源；
// 返回匿名身份不代表凭据有效。超时只限制网络请求，探测不会执行外部认证插件。
func (prober) Probe(ctx context.Context, config *api.Config, limit time.Duration) Result {
	details, err := Describe(config, config.CurrentContext)
	if err != nil {
		return Result{Status: Invalid}
	}
	if auth := config.AuthInfos[details.User]; auth != nil && (auth.Exec != nil || auth.AuthProvider != nil) {
		return Result{Status: ExternalAuth}
	}
	cfg, err := clientcmd.NewNonInteractiveClientConfig(*config, details.Context, &clientcmd.ConfigOverrides{}, nil).ClientConfig()
	if err != nil {
		return Result{Status: Invalid}
	}
	cfg.Timeout = limit
	client, err := rest.HTTPClientFor(cfg)
	if err != nil {
		if isTLS(err) || len(cfg.CAData) > 0 || cfg.CAFile != "" || len(cfg.CertData) > 0 || cfg.CertFile != "" {
			return Result{Status: TLSError}
		}
		return Result{Status: Invalid}
	}
	defer client.CloseIdleConnections()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	base, err := url.Parse(cfg.Host)
	if err != nil {
		return Result{Status: Invalid}
	}
	base.RawQuery, base.Fragment, base.RawFragment, base.ForceQuery = "", "", "", false
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	version := make(chan string, 1)
	go func() { version <- probeVersion(ctx, client, base.JoinPath("version").String()) }()
	var result Result
	for _, reviewVersion := range []string{"v1", "v1beta1", "v1alpha1"} {
		status, httpStatus := probeIdentity(ctx, client, base, reviewVersion)
		result.Status = status
		result.ReviewAttempts = append(result.ReviewAttempts, ReviewAttempt{Version: reviewVersion, HTTPStatus: httpStatus})
		if status != UnsupportedReview {
			break
		}
	}
	if result.Status == Available && base.Scheme != "https" {
		// client-go 不会通过明文 HTTP 发送 kubeconfig 凭据。
		result.Status = Unverified
	}
	result.Version = <-version
	return result
}

var gitVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9.+-]{0,100}$`)

func probeVersion(ctx context.Context, client *http.Client, endpoint string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var body struct{ GitVersion string }
	if res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&body) == nil && gitVersion.MatchString(body.GitVersion) {
		return body.GitVersion
	}
	return ""
}

func probeIdentity(ctx context.Context, client *http.Client, base *url.URL, version string) (status string, httpStatus int) {
	apiVersion := "authentication.k8s.io/" + version
	endpoint := base.JoinPath("apis", apiVersion, "selfsubjectreviews")
	review := `{"apiVersion":"` + apiVersion + `","kind":"SelfSubjectReview"}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), strings.NewReader(review))
	if err != nil {
		return Invalid, 0
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return Timeout, 0
		case isTLS(err):
			return TLSError, 0
		default:
			return Network, 0
		}
	}
	defer res.Body.Close()
	return reviewStatus(res), res.StatusCode
}

func reviewStatus(res *http.Response) string {
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return Authentication
	case http.StatusForbidden:
		return Forbidden
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusGone:
		// 这三种状态都表示当前端点不可用；仅此时尝试旧版端点。
		return UnsupportedReview
	case http.StatusOK, http.StatusCreated:
		// 只有这两个成功状态能证明返回了身份检查结果。
	default:
		switch {
		case res.StatusCode >= 200 && res.StatusCode < 300:
			return InvalidReviewResponse
		case res.StatusCode >= 500 && res.StatusCode < 600:
			return ReviewServerError
		default:
			return UnexpectedReviewStatus
		}
	}
	const maxReviewSize = 256 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReviewSize+1))
	if errors.Is(err, context.DeadlineExceeded) {
		return Timeout
	}
	var body struct {
		Kind   string
		Status struct {
			UserInfo struct{ Username string }
		}
	}
	if err != nil || len(data) > maxReviewSize || json.Unmarshal(data, &body) != nil || body.Kind != "SelfSubjectReview" || body.Status.UserInfo.Username == "" {
		return InvalidReviewResponse
	}
	if body.Status.UserInfo.Username == "system:anonymous" {
		return Authentication
	}
	return Available
}

func isTLS(err error) bool {
	var verification *tls.CertificateVerificationError
	var invalid x509.CertificateInvalidError
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var header tls.RecordHeaderError
	if errors.As(err, &verification) || errors.As(err, &invalid) || errors.As(err, &unknown) ||
		errors.As(err, &hostname) || errors.As(err, &header) {
		return true
	}
	// 部分 TLS 握手失败没有公开的错误类型，例如远端拒绝证书。
	return strings.Contains(err.Error(), "tls:")
}
