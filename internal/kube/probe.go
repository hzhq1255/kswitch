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
	Available      = "available"
	Authentication = "authentication failed"
	Forbidden      = "permission denied"
	TLSError       = "TLS error"
	Network        = "network unavailable"
	Timeout        = "timeout"
	Invalid        = "invalid config"
	ExternalAuth   = "external authentication required"
	Unverified     = "identity unverified"
)

type Result struct {
	Status, Version string
}

// Probe tests version and effective identity independently. A SelfSubjectReview
// is a non-persistent API review; an anonymous result is not credential success.
// The timeout covers network calls only: probe never executes a credential plugin.
func Probe(ctx context.Context, config *api.Config, limit time.Duration) Result {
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
	status := probeIdentity(ctx, client, base.JoinPath("apis/authentication.k8s.io/v1/selfsubjectreviews").String())
	if status == Available && base.Scheme != "https" {
		// client-go does not send kubeconfig credentials over cleartext HTTP.
		status = Unverified
	}
	return Result{Status: status, Version: <-version}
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

func probeIdentity(ctx context.Context, client *http.Client, endpoint string) string {
	const review = `{"apiVersion":"authentication.k8s.io/v1","kind":"SelfSubjectReview"}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(review))
	if err != nil {
		return Invalid
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return Timeout
		case isTLS(err):
			return TLSError
		default:
			return Network
		}
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return Authentication
	case http.StatusForbidden:
		return Forbidden
	case http.StatusOK, http.StatusCreated:
		var body struct {
			Kind   string
			Status struct {
				UserInfo struct{ Username string }
			}
		}
		if json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&body) != nil || body.Kind != "SelfSubjectReview" || body.Status.UserInfo.Username == "" {
			return Unverified
		}
		if body.Status.UserInfo.Username == "system:anonymous" {
			return Authentication
		}
		return Available
	default:
		return Unverified
	}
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
	// Some TLS handshake failures (including remote certificate rejection)
	// don't have exported error types.
	return strings.Contains(err.Error(), "tls:")
}
