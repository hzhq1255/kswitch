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
	Available               = "available"
	Authentication          = "authentication failed"
	Forbidden               = "permission denied"
	TLSError                = "TLS error"
	Network                 = "network unavailable"
	Timeout                 = "timeout"
	Invalid                 = "invalid config"
	ExternalAuth            = "external authentication required"
	Unverified              = "identity unverified"
	UnsupportedReview       = "identity review API unavailable"
	InvalidReviewResponse   = "invalid identity review response"
	ReviewServerError       = "identity review server error"
	UnexpectedReviewStatus  = "unexpected identity review HTTP status"
	Verified                = "identity verified"
	InvalidServiceResponse  = "invalid service response"
	UnexpectedServiceStatus = "unexpected service HTTP status"
)

type ReviewAttempt struct {
	Version    string
	HTTPStatus int // 没有收到 HTTP 响应时为 0。
}

type Result struct {
	// Status 是服务可用性分类（会持久化），只由版本端点决定。
	Status string
	// Version 仅在版本端点返回合法 gitVersion 时填写。
	Version string
	// Identity 是身份检查的分类（不参与持久化）；没有发起身份请求时为空。
	Identity string
	// ReviewAttempts 记录身份检查的版本回退过程。
	ReviewAttempts []ReviewAttempt
}

type Prober interface {
	Probe(context.Context, *api.Config, time.Duration) Result
}

type prober struct{}

func NewProber() Prober { return prober{} }

// Probe 以版本端点判定服务可用性，并并行检查当前身份。SelfSubjectReview
// 不持久化资源；身份结果只作为附属信息，不影响 Status。超时只限制网络请求，
// 探测不会执行外部认证插件。
func (prober) Probe(ctx context.Context, config *api.Config, limit time.Duration) Result {
	details, err := Describe(config, config.CurrentContext)
	if err != nil {
		return Result{Status: Invalid}
	}
	if auth := config.AuthInfos[details.User]; auth != nil && (auth.Exec != nil || auth.AuthProvider != nil) {
		// 本地凭据前置条件不满足，未发起任何服务请求。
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
	version := make(chan versionResult, 1)
	go func() { version <- probeVersion(ctx, client, base.JoinPath("version").String()) }()
	var result Result
	for _, reviewVersion := range []string{"v1", "v1beta1", "v1alpha1"} {
		identity, httpStatus := probeIdentity(ctx, client, base, reviewVersion)
		result.Identity = identity
		result.ReviewAttempts = append(result.ReviewAttempts, ReviewAttempt{Version: reviewVersion, HTTPStatus: httpStatus})
		if identity != UnsupportedReview {
			break
		}
	}
	v := <-version
	result.Status, result.Version = v.status, v.version
	return result
}

var gitVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9.+-]{0,100}$`)

type versionResult struct {
	status  string
	version string
}

// probeVersion 是服务可用性的唯一判定来源：只有 HTTP 200 且 gitVersion
// 合法才算 Available。
func probeVersion(ctx context.Context, client *http.Client, endpoint string) versionResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return versionResult{status: Invalid}
	}
	res, err := client.Do(req)
	if err != nil {
		return versionResult{status: transportStatus(err)}
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return versionResult{status: Authentication}
	case http.StatusForbidden:
		return versionResult{status: Forbidden}
	case http.StatusOK:
		var body struct{ GitVersion string }
		err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&body)
		if errors.Is(err, context.DeadlineExceeded) {
			return versionResult{status: Timeout}
		}
		if err != nil || !gitVersion.MatchString(body.GitVersion) {
			return versionResult{status: InvalidServiceResponse}
		}
		return versionResult{status: Available, version: body.GitVersion}
	default:
		return versionResult{status: UnexpectedServiceStatus}
	}
}

func probeIdentity(ctx context.Context, client *http.Client, base *url.URL, version string) (identity string, httpStatus int) {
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
		return transportStatus(err), 0
	}
	defer res.Body.Close()
	return identityStatus(res), res.StatusCode
}

func transportStatus(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return Timeout
	case isTLS(err):
		return TLSError
	default:
		return Network
	}
}

func identityStatus(res *http.Response) string {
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
	return Verified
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
