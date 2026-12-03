package terminal

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/commands/probe"
	"github.com/hzhq1255/kswitch/internal/kube"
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

func TestLateProbeCancellationKeepsPublicationResult(t *testing.T) {
	for _, test := range []struct {
		label, want string
		targets     []catalog.Entry
		writeErr    error
	}{
		{"成功不报取消", kube.Available, []catalog.Entry{{Name: "first"}}, nil},
		{"保留写库错误", "write failed", []catalog.Entry{{Name: "first"}}, errors.New("write failed")},
		{"保留批次已完成项", "Probe canceled; completed results were kept.", []catalog.Entry{{Name: "first"}, {Name: "second"}}, nil},
	} {
		t.Run(test.label, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var out bytes.Buffer
			a := app{observation: lateCancelProbe{cancel: cancel, err: test.writeErr}, out: &out, lang: english}
			err := a.probeEntries(ctx, test.targets, time.Second)
			if (err != nil) != (test.writeErr != nil) || errors.Is(err, context.Canceled) ||
				!strings.Contains(out.String(), test.want) || strings.Contains(out.String(), "second") {
				t.Fatalf("迟到取消覆盖了用例结果: output=%q, err=%v", out.String(), err)
			}
		})
	}
}
