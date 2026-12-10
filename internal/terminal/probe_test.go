package terminal

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/commands/probe"
	"github.com/hzhq1255/kubenav/internal/kube"
)

type lateCancelProbe struct {
	probe.Observation
	cancel func()
	err    error
}

func (p lateCancelProbe) ProbeEntry(context.Context, string, time.Duration) (kube.Result, error) {
	// 用例返回前模拟用户按键，结果已经由发布阶段确定。
	p.cancel()
	return kube.Result{Status: kube.Available}, p.err
}

func TestProbeTableLocalizesAndAlignsColumns(t *testing.T) {
	rows := []probeRow{
		{name: "测试", id: "unneeded-id", result: kube.Result{
			Status: kube.Available, Version: "v1.27.10", Identity: kube.UnsupportedReview,
			ReviewAttempts: []kube.ReviewAttempt{
				{Version: "v1", HTTPStatus: 404},
				{Version: "v1beta1", HTTPStatus: 404},
				{Version: "v1alpha1", HTTPStatus: 404},
			},
		}},
		{name: "prod", result: kube.Result{
			Status: kube.Available, Version: "v1.34.0", Identity: kube.Verified,
			ReviewAttempts: []kube.ReviewAttempt{{Version: "v1", HTTPStatus: 201}},
		}},
		{name: "proxy", result: kube.Result{
			Status: kube.InvalidServiceResponse, Identity: kube.Timeout,
			ReviewAttempts: []kube.ReviewAttempt{{Version: "v1"}},
		}},
		{name: "gone", err: errors.New("selected entry no longer exists")},
	}
	for _, test := range []struct {
		label string
		lang  language
		want  string
	}{
		{"en", english, `┌───────┬─────────────┬─────────────────────────────────┬─────────────────────────────────┬─────────────────────────────────────┐
│ NAME  │ K8S VERSION │             SERVICE             │            IDENTITY             │             REVIEW API              │
╞═══════╪═════════════╪═════════════════════════════════╪═════════════════════════════════╪═════════════════════════════════════╡
│ 测试  │  v1.27.10   │            available            │ identity review API unavailable │ v1:404 → v1beta1:404 → v1alpha1:404 │
│ prod  │   v1.34.0   │            available            │        identity verified        │               v1:201                │
│ proxy │      —      │    invalid service response     │             timeout             │                v1:—                 │
│ gone  │      —      │ selected entry no longer exists │                —                │                  —                  │
└───────┴─────────────┴─────────────────────────────────┴─────────────────────────────────┴─────────────────────────────────────┘
`},
		{"zh-CN", simplifiedChinese, `┌───────┬─────────────────┬────────────────────┬────────────────────┬─────────────────────────────────────┐
│ 名称  │ Kubernetes 版本 │      服务状态      │      身份检查      │              检查接口               │
╞═══════╪═════════════════╪════════════════════╪════════════════════╪═════════════════════════════════════╡
│ 测试  │    v1.27.10     │      服务可用      │ 身份检查接口不可用 │ v1:404 → v1beta1:404 → v1alpha1:404 │
│ prod  │     v1.34.0     │      服务可用      │     身份已认证     │               v1:201                │
│ proxy │        —        │    服务响应无效    │        超时        │                v1:—                 │
│ gone  │        —        │ 所选条目已不存在。 │         —          │                  —                  │
└───────┴─────────────────┴────────────────────┴────────────────────┴─────────────────────────────────────┘
`},
	} {
		t.Run(test.label, func(t *testing.T) {
			var out bytes.Buffer
			a := app{out: &out, lang: test.lang}
			a.writeProbeTable(rows)
			if got := out.String(); got != test.want {
				t.Fatalf("探测表格不匹配：\n%s\n期望：\n%s", got, test.want)
			}
		})
	}
}

func TestProbeTableOnlyShowsIDsForDuplicateNames(t *testing.T) {
	var out bytes.Buffer
	a := app{out: &out, lang: english}
	a.writeProbeTable([]probeRow{
		{name: "team", id: "first-id", result: kube.Result{Status: kube.Available}},
		{name: "team", id: "second-id", result: kube.Result{Status: kube.Forbidden}},
		{name: "other\tteam", id: "hidden-id", result: kube.Result{Status: kube.Available}},
	})
	got := out.String()
	if !strings.Contains(got, "team (first-id)") || !strings.Contains(got, "team (second-id)") ||
		!strings.Contains(got, "other�team") || strings.Contains(got, "hidden-id") {
		t.Fatalf("探测表格的名称未正确消歧或转义：\n%s", got)
	}
}

func TestProbeResultExitDecision(t *testing.T) {
	for _, test := range []struct {
		label, service, identity, failure string
	}{
		{"身份已认证", kube.Available, kube.Verified, ""},
		{"身份未检查", kube.Available, "", ""},
		{"身份接口不可用", kube.Available, kube.UnsupportedReview, ""},
		{"身份检查权限不足", kube.Available, kube.Forbidden, ""},
		{"身份检查超时", kube.Available, kube.Timeout, ""},
		{"身份检查服务错误", kube.Available, kube.ReviewServerError, ""},
		{"身份认证失败", kube.Available, kube.Authentication, "探测失败：认证失败"},
		{"服务认证失败", kube.Authentication, kube.Verified, "探测失败：认证失败"},
		{"服务权限不足", kube.Forbidden, kube.Verified, "探测失败：权限不足"},
		{"服务超时优先", kube.Timeout, kube.Authentication, "探测失败：超时"},
		{"服务响应无效", kube.InvalidServiceResponse, kube.Verified, "探测失败：服务响应无效"},
		{"意外服务状态", kube.UnexpectedServiceStatus, kube.Verified, "探测失败：服务返回意外 HTTP 状态"},
		{"需要外部认证", kube.ExternalAuth, "", "探测失败：需要外部认证"},
	} {
		t.Run(test.label, func(t *testing.T) {
			a := app{lang: simplifiedChinese}
			err := a.probeResultError(kube.Result{Status: test.service, Identity: test.identity})
			if err == nil && test.failure != "" || err != nil && err.Error() != test.failure {
				t.Fatalf("退出原因不匹配: got %v, want %q", err, test.failure)
			}
		})
	}
}

func TestProbeStatusTranslationsCanFilterHistory(t *testing.T) {
	for display, want := range map[string]string{
		"可用":             kube.Available,
		"服务可用":           kube.Available,
		"服务响应无效":         kube.InvalidServiceResponse,
		"服务返回意外 HTTP 状态": kube.UnexpectedServiceStatus,
		"身份检查接口不可用":      kube.UnsupportedReview,
	} {
		if got := simplifiedChinese.canonicalProbeStatus(display); got != want {
			t.Errorf("状态筛选 %q = %q, want %q", display, got, want)
		}
	}
}

func TestLateProbeCancellationKeepsPublicationResult(t *testing.T) {
	for _, test := range []struct {
		label, want string
		targets     []catalog.Entry
		writeErr    error
	}{
		{"成功不报取消", kube.Available, []catalog.Entry{{Name: "first"}}, nil},
		{"保留写库错误", "write failed", []catalog.Entry{{Name: "first"}}, errors.New("write failed")},
		{"保留批次已完成项", kube.Available, []catalog.Entry{{Name: "first"}, {Name: "second"}}, nil},
	} {
		t.Run(test.label, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var out bytes.Buffer
			a := app{observation: lateCancelProbe{cancel: cancel, err: test.writeErr}, out: &out, lang: english}
			err := a.probeEntries(ctx, test.targets, time.Second)
			got := out.String()
			if (err != nil) != (test.writeErr != nil) || errors.Is(err, context.Canceled) ||
				!strings.Contains(got, "first") || !strings.Contains(got, test.want) || strings.Contains(got, "second") {
				t.Fatalf("迟到取消覆盖了用例结果: output=%q, err=%v", got, err)
			}
			if !strings.HasPrefix(got, "┌") || !strings.HasSuffix(got, "┘\n") {
				t.Fatalf("探测输出只能包含表格: output=%q", got)
			}
		})
	}
}
