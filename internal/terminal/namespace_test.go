package terminal

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/commands/activation"
	"github.com/hzhq1255/kubenav/internal/kube"
	"github.com/rivo/tview"
)

type fakeNamespaces struct {
	localCandidates   func(string) (activation.NamespaceCandidates, error)
	candidates        func(string, time.Duration) (activation.NamespaceCandidates, error)
	candidatesContext func(context.Context, string, time.Duration) (activation.NamespaceCandidates, error)
	switchTo          func(string, string) (activation.NamespaceChange, error)
}

func (f fakeNamespaces) LocalCandidates(env string) (activation.NamespaceCandidates, error) {
	return f.localCandidates(env)
}

func (f fakeNamespaces) Candidates(env string, timeout time.Duration) (activation.NamespaceCandidates, error) {
	return f.candidates(env, timeout)
}

func (f fakeNamespaces) CandidatesContext(ctx context.Context, env string, timeout time.Duration) (activation.NamespaceCandidates, error) {
	return f.candidatesContext(ctx, env, timeout)
}

func (f fakeNamespaces) Switch(env, namespace string) (activation.NamespaceChange, error) {
	return f.switchTo(env, namespace)
}

func TestNamespaceDirectSwitch(t *testing.T) {
	env := isolate(t)
	path := filepath.Join(env.home, "session.yaml")
	t.Setenv("KUBECONFIG", path)
	var out, stderr bytes.Buffer
	a := testApp(env, english)
	a.out = &out
	a.console = console{in: bufio.NewReader(strings.NewReader("")), out: &stderr}
	a.namespaces = fakeNamespaces{
		switchTo: func(env, namespace string) (activation.NamespaceChange, error) {
			if env != path || namespace != "team-a" {
				t.Fatalf("Switch(%q, %q), want (%q, %q)", env, namespace, path, "team-a")
			}
			return activation.NamespaceChange{Name: "production\nentry", ID: "test-id", Namespace: "team-a"}, nil
		},
	}
	if err := a.executeCobra([]string{"ns", "team-a"}); err != nil ||
		out.String() != "Switched namespace to team-a (production�entry)\n" || stderr.Len() != 0 {
		t.Fatalf("stdout %q, stderr %q, error %v", &out, &stderr, err)
	}
}

func TestNamespaceNumberedMenu(t *testing.T) {
	env := isolate(t)
	path := filepath.Join(env.home, "effective.yaml")
	put(t, path, config("https://namespace.example.invalid", "test-only"))
	t.Setenv("KUBECONFIG", path)
	for _, tc := range []struct {
		name, input string
		names       []string
		online      bool
		reason      string
		lang        language
		wantOutput  string
		wantError   string
		menuParts   []string
		omit        []string
	}{
		{
			name: "online", input: "1\n", names: []string{"apps"}, online: true, reason: kube.Forbidden, lang: english,
			wantOutput: "Switched namespace to apps (work)\n",
			menuParts:  []string{"Choose a namespace (* = current)\n", "1.   apps\n", "q or Enter to cancel"},
			omit:       []string{"team", "Server namespaces unavailable"},
		},
		{
			name: "offline zh-CN", input: "1\n", names: []string{"apps", "team"}, reason: kube.Forbidden, lang: simplifiedChinese,
			wantOutput: "已切换命名空间：apps（work）\n",
			menuParts:  []string{"在线命名空间不可用（权限不足），仅显示本地候选。\n", "1.   apps\n", "2. * team\n", "q 或直接回车取消"},
		},
		{
			name: "offline en", input: "1\n", names: []string{"apps"}, reason: kube.Timeout, lang: english,
			wantOutput: "Switched namespace to apps (work)\n",
			menuParts:  []string{"Server namespaces unavailable (timeout); showing local candidates.\n"},
		},
		{
			name: "offline without reason", input: "q\n", names: []string{"team"}, lang: english,
			omit: []string{"Server namespaces unavailable", "showing local candidates"},
		},
		{
			name: "empty server list", input: "1\n", online: true, lang: english,
			wantError: "No matching namespaces",
			omit:      []string{"team", "Server namespaces unavailable", "Choose a namespace"},
		},
		{name: "q cancels", input: "q\n", names: []string{"team"}, online: true},
		{name: "empty cancels", input: "\n", names: []string{"team"}, online: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, write, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			if _, err := write.WriteString(tc.input); err != nil {
				_ = write.Close()
				t.Fatal(err)
			}
			if err := write.Close(); err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			a := testApp(env, tc.lang)
			a.out = &out
			a.terminal = isTerminal(in)
			a.console = console{in: bufio.NewReader(in), out: &stderr, lang: tc.lang}
			queried, switched := false, false
			a.namespaces = fakeNamespaces{
				candidates: func(env string, timeout time.Duration) (activation.NamespaceCandidates, error) {
					queried = true
					if env != path || timeout != 5*time.Second {
						t.Fatalf("Candidates(%q, %v), want (%q, 5s)", env, timeout, path)
					}
					return activation.NamespaceCandidates{Names: tc.names, Online: tc.online, Reason: tc.reason}, nil
				},
				switchTo: func(env, namespace string) (activation.NamespaceChange, error) {
					switched = true
					if env != path || namespace != "apps" {
						t.Fatalf("Switch(%q, %q), want (%q, apps)", env, namespace, path)
					}
					return activation.NamespaceChange{Name: "work", Namespace: namespace}, nil
				},
			}
			err = a.executeCobra([]string{"ns"})
			switch {
			case tc.wantError != "":
				if err == nil || err.Error() != tc.wantError || switched {
					t.Errorf("error %v, switched %v; want %q without switch", err, switched, tc.wantError)
				}
			case tc.wantOutput == "":
				if !errors.Is(err, errCancelled) || switched {
					t.Errorf("cancel: error %v, switched %v", err, switched)
				}
			default:
				if err != nil || !switched {
					t.Errorf("select: error %v, switched %v", err, switched)
				}
			}
			if !queried || out.String() != tc.wantOutput {
				t.Errorf("queried %v, stdout %q; want stdout %q", queried, &out, tc.wantOutput)
			}
			for _, part := range tc.menuParts {
				if !strings.Contains(stderr.String(), part) {
					t.Errorf("menu missing %q: %q", part, &stderr)
				}
			}
			for _, part := range tc.omit {
				if strings.Contains(stderr.String(), part) {
					t.Errorf("menu unexpectedly includes %q: %q", part, &stderr)
				}
			}
		})
	}
}

func TestNamespacePickerSearchAndCancel(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events []tcell.Event
		want   string
	}{
		{"filter and select", append(typedRunes("OPS"), pickerKey(tcell.KeyEnter)), "devops"},
		{"move and select", []tcell.Event{pickerKey(tcell.KeyDown), pickerKey(tcell.KeyEnter)}, "team"},
		{"escape", []tcell.Event{pickerKey(tcell.KeyEscape)}, ""},
		{"ctrl-c", []tcell.Event{pickerKey(tcell.KeyCtrlC)}, ""},
		{"no match ignores enter", append(typedRunes("z"), pickerKey(tcell.KeyEnter), pickerKey(tcell.KeyEscape)), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen := &pickerScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), events: tc.events}
			var frame string
			screen.capture = func(contents string) { frame = contents }
			type result struct {
				name string
				err  error
			}
			done := make(chan result, 1)
			go func() {
				got, err := (app{lang: english}).chooseNamespaceOnScreen(screen, []string{"devops", "team"}, "team", nil)
				done <- result{got, err}
			}()
			select {
			case got := <-done:
				if tc.want == "" && !errors.Is(got.err, errCancelled) ||
					tc.want != "" && (got.err != nil || got.name != tc.want) {
					t.Errorf("命名空间选择得到 %q, %v，期望 %q", got.name, got.err, tc.want)
				}
				if tc.name == "no match ignores enter" && !strings.Contains(frame, "No matching namespaces") {
					t.Errorf("无结果画面不正确:\n%s", frame)
				}
			case <-time.After(3 * time.Second):
				_ = screen.PostEvent(pickerKey(tcell.KeyEscape))
				t.Fatal("命名空间选择器未响应")
			}
		})
	}
}

func TestNamespacePickerStylesAndAlignment(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 8)

	view := namespacePicker{Box: tview.NewBox(), search: tview.NewInputField(), lang: simplifiedChinese,
		names: []string{"apps", "team"}, active: "team", hint: "在线命名空间不可用（权限不足），仅显示本地候选。",
	}
	view.SetRect(0, 0, 100, 8)
	view.filter("")
	view.Draw(screen)
	assertPickerText(t, screen, 0, 0, "↑↓ 移动  输入即筛选  Enter 确认  Esc 取消")
	assertPickerText(t, screen, 0, 1, "? 选择命名空间")
	assertPickerText(t, screen, 0, 2, view.hint)
	assertPickerText(t, screen, 2, 3, "›    apps")
	assertPickerText(t, screen, 2, 4, "  *  team")

	assertStyle := func(x, y int, wantFg tcell.Color, wantAttr tcell.AttrMask) {
		t.Helper()
		_, _, style, _ := screen.GetContent(x, y)
		if fg, bg, attr := style.Decompose(); fg != wantFg || bg != tcell.ColorDefault || attr != wantAttr {
			t.Errorf("(%d, %d) 样式 %v %v %v；期望 %v 默认背景 %v", x, y, fg, bg, attr, wantFg, wantAttr)
		}
	}
	assertStyle(0, 1, tuiAccent, tcell.AttrBold)
	assertStyle(0, 2, tcell.ColorDefault, tcell.AttrDim)
	assertStyle(2, 3, tcell.ColorLime, tcell.AttrBold)
	assertStyle(7, 3, tcell.ColorRed, tcell.AttrBold)
	assertStyle(7, 4, tcell.ColorDefault, tcell.AttrNone)

	view.lang, view.hint = english, ""
	view.names = []string{"apps"}
	view.filter("")
	screen.Clear()
	view.Draw(screen)
	assertPickerText(t, screen, 0, 0, "↑↓ Move  Type to filter  Enter Select  Esc Cancel")
	assertPickerText(t, screen, 0, 1, "? Choose a namespace")
	assertPickerText(t, screen, 2, 2, "›    apps")
	assertPickerText(t, screen, 0, 3, strings.Repeat(" ", 100))
}

type namespaceSelection struct {
	name string
	err  error
}

type namespaceSimulation struct {
	screen *pickerScreen
	frames chan string
	done   chan namespaceSelection
}

func simulateNamespacePicker(t *testing.T, a app, env string, events ...tcell.Event) namespaceSimulation {
	t.Helper()
	p := namespaceSimulation{
		frames: make(chan string, 16),
		done:   make(chan namespaceSelection, 1),
	}
	p.screen = &pickerScreen{
		SimulationScreen: tcell.NewSimulationScreen("UTF-8"),
		events:           events,
		capture: func(frame string) {
			select {
			case p.frames <- frame:
			default:
			}
		},
	}
	go func() {
		name, err := a.chooseInteractiveNamespace(p.screen, env)
		p.done <- namespaceSelection{name, err}
	}()
	t.Cleanup(func() { _ = p.screen.PostEvent(pickerKey(tcell.KeyEscape)) })
	return p
}

func (p namespaceSimulation) press(t *testing.T, key tcell.Key) {
	t.Helper()
	if err := p.screen.PostEvent(pickerKey(key)); err != nil {
		t.Fatal(err)
	}
}

func TestNamespacePickerRefreshDoesNotBlockOrResetSelection(t *testing.T) {
	const env = "/local/config"
	const loading = "Loading namespaces from the server…"
	a := app{lang: english, namespaces: fakeNamespaces{
		localCandidates: func(got string) (activation.NamespaceCandidates, error) {
			if got != env {
				t.Errorf("LocalCandidates(%q), want %q", got, env)
			}
			return activation.NamespaceCandidates{Names: []string{"default", "ops-local", "ops-team"}, Current: "ops-team"}, nil
		},
		candidatesContext: func(ctx context.Context, got string, timeout time.Duration) (activation.NamespaceCandidates, error) {
			if got != env || timeout != defaultProbeTimeout {
				t.Errorf("CandidatesContext(%q, %v), want (%q, %v)", got, timeout, env, defaultProbeTimeout)
			}
			timer := time.NewTimer(2500 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return activation.NamespaceCandidates{}, ctx.Err()
			case <-timer.C:
				return activation.NamespaceCandidates{
					Names: []string{"api", "ops-east", "ops-server", "ops-team"}, Online: true,
				}, nil
			}
		},
	}}
	start := time.Now()
	p := simulateNamespacePicker(t, a, env, append(typedRunes("OPS"), pickerKey(tcell.KeyDown))...)
	select {
	case first := <-p.frames:
		elapsed := time.Since(start)
		t.Logf("首帧：%v", elapsed)
		if elapsed >= 300*time.Millisecond || !strings.Contains(first, "Choose a namespace") ||
			!strings.Contains(first, loading) || !strings.Contains(first, "ops-local") || !strings.Contains(first, "*  ops-team") {
			t.Fatalf("首帧未及时显示本地候选、加载提示及当前标记：%v\n%s", elapsed, first)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("首帧未在 300ms 内显示")
	}
	deadline := time.After(4 * time.Second)
	for {
		select {
		case frame := <-p.frames:
			if strings.Contains(frame, loading) {
				continue
			}
			t.Logf("服务端候选：%v", time.Since(start))
			if !strings.Contains(frame, "Search: OPS") || !strings.Contains(frame, "ops-server") ||
				!strings.Contains(frame, "› *  ops-team") || strings.Contains(frame, "ops-local") ||
				strings.Contains(frame, "default") || strings.Contains(frame, "api") {
				t.Fatalf("刷新后未保留筛选或选择，或并非仅服务器候选：\n%s", frame)
			}
			p.press(t, tcell.KeyEnter)
			select {
			case got := <-p.done:
				if got.name != "ops-team" || got.err != nil {
					t.Fatalf("确认得到 %q、%v；期望 ops-team", got.name, got.err)
				}
			case <-deadline:
				t.Fatal("确认后未退出")
			}
			return
		case <-deadline:
			t.Fatal("未收到服务端候选")
		}
	}
}

func TestNamespacePickerCancelDuringRefresh(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  tcell.Key
	}{
		{"escape", tcell.KeyEscape},
		{"ctrl-c", tcell.KeyCtrlC},
		{"select local", tcell.KeyEnter},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan struct{})
			cancelled := make(chan struct{})
			a := app{lang: english, namespaces: fakeNamespaces{
				localCandidates: func(string) (activation.NamespaceCandidates, error) {
					return activation.NamespaceCandidates{Names: []string{"local"}}, nil
				},
				candidatesContext: func(ctx context.Context, _ string, _ time.Duration) (activation.NamespaceCandidates, error) {
					close(started)
					<-ctx.Done()
					close(cancelled)
					return activation.NamespaceCandidates{}, ctx.Err()
				},
			}}
			p := simulateNamespacePicker(t, a, "")
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("未发起服务端请求")
			}
			start := time.Now()
			p.press(t, tc.key)
			deadline := time.After(300 * time.Millisecond)
			select {
			case result := <-p.done:
				t.Logf("按键至退出：%v", time.Since(start))
				if tc.key == tcell.KeyEnter {
					if result.name != "local" || result.err != nil {
						t.Fatalf("选择本地候选：得到 %+v", result)
					}
				} else if !errors.Is(result.err, errCancelled) {
					t.Fatalf("取消得到 %+v", result)
				}
			case <-deadline:
				t.Fatal("退出等待了服务端请求")
			}
			select {
			case <-cancelled:
			case <-deadline:
				t.Fatal("取消没有传到服务端请求")
			}
		})
	}
}

func TestNamespacePickerOfflineRefreshKeepsLocalResults(t *testing.T) {
	a := app{lang: simplifiedChinese, namespaces: fakeNamespaces{
		localCandidates: func(string) (activation.NamespaceCandidates, error) {
			return activation.NamespaceCandidates{Names: []string{"local-only"}}, nil
		},
		candidatesContext: func(context.Context, string, time.Duration) (activation.NamespaceCandidates, error) {
			return activation.NamespaceCandidates{Names: []string{"discard-me"}, Reason: kube.Forbidden}, nil
		},
	}}
	p := simulateNamespacePicker(t, a, "")
	deadline := time.After(time.Second)
	select {
	case first := <-p.frames:
		// 模拟屏为宽字符的第二格插入占位空格。
		if !strings.Contains(strings.ReplaceAll(first, " ", ""), "正在从服务端加载命名空间…") {
			t.Fatalf("首帧缺少加载提示：\n%s", first)
		}
	case <-deadline:
		t.Fatal("未收到首帧")
	}
	select {
	case last := <-p.frames:
		if !strings.Contains(strings.ReplaceAll(last, " ", ""), "在线命名空间不可用（权限不足），仅显示本地候选。") ||
			!strings.Contains(last, "local-only") || strings.Contains(last, "discard-me") {
			t.Fatalf("离线刷新结果不正确：\n%s", last)
		}
	case <-deadline:
		t.Fatal("未收到离线提示")
	}
	p.press(t, tcell.KeyEscape)
	select {
	case got := <-p.done:
		if !errors.Is(got.err, errCancelled) {
			t.Fatalf("取消得到 %+v", got)
		}
	case <-deadline:
		t.Fatal("取消后未退出")
	}
}

func TestNamespacePickerClampsWhenSelectedNameDisappears(t *testing.T) {
	v := namespacePicker{
		search: tview.NewInputField().SetText("ops"),
		names:  []string{"ops-a", "ops-b", "ops-c"},
	}
	v.filter("ops")
	v.move(2)
	v.replaceNames([]string{"api", "ops-new"})
	if v.current != 0 || len(v.visible) != 1 || v.visible[0] != "ops-new" {
		t.Fatalf("选中项消失后列表为 %v，选中索引 %d", v.visible, v.current)
	}
	v.replaceNames(nil)
	if len(v.visible) != 0 || v.current != 0 || v.search.GetText() != "ops" {
		t.Fatalf("空服务端列表未覆盖旧候选或保留筛选：列表 %v，选中索引 %d，筛选 %q", v.visible, v.current, v.search.GetText())
	}
}

func TestNamespaceRoutingAndHelp(t *testing.T) {
	env := isolate(t)
	t.Setenv("_KSWITCH_ZSH_WRAPPER", "")
	source := filepath.Join(env.home, "source.yaml")
	put(t, source, config("https://namespace.example.invalid", "test-only"))
	invoke(t, "y\n", "import", "--no-edit", "--name", "ns", source)
	entry := entries(t, env.store)[0]
	if got := invoke(t, "", "help"); !strings.Contains(got, "kubenav ns [NAMESPACE]") {
		t.Errorf("ns missing from help: %q", got)
	}
	if got := invoke(t, "", "__command_metadata", "commands"); !strings.Contains(got, "\nns\n") {
		t.Errorf("ns missing from command metadata: %q", got)
	}
	var out, stderr bytes.Buffer
	if code := Execute([]string{"ns"}, strings.NewReader(""), &out, &stderr); code != 1 ||
		out.Len() != 0 || !strings.Contains(stderr.String(), "specify a namespace with 'kubenav ns NAMESPACE'") {
		t.Fatalf("bare ns without input: exit %d, stdout %q, stderr %q", code, &out, &stderr)
	}
	if got := invoke(t, "", "-e", "ns"); got != env.store.Path(entry.ID)+"\n" {
		t.Errorf("unexpected session path: %q", got)
	}
	if got := invoke(t, "", "use", "ns"); !strings.HasPrefix(got, "Global default: ns (") {
		t.Errorf("entry named ns not reachable via use: %q", got)
	}
	if got := invoke(t, "", "ns", "backend"); got != "Switched namespace to backend (ns)\n" {
		t.Errorf("unexpected namespace confirmation: %q", got)
	}
	if got := invoke(t, "", "current", "--prompt"); got != "ns\nshared\nbackend\n" {
		t.Errorf("unexpected effective configuration: %q", got)
	}
}

func TestNamespaceInvalidNameLocalized(t *testing.T) {
	env := isolate(t)
	put(t, env.settingsPath, `{"language":"zh-CN"}`)
	longName := strings.Repeat("a", 64)
	for _, tc := range []struct{ arg, want string }{
		{"", "命名空间不能为空。"},
		{"Bad_Name", `命名空间 "Bad_Name" 只能含小写字母、数字或连字符`},
		{longName, `命名空间 "` + longName + `" 不能超过 63 个字符。`},
	} {
		var out, stderr bytes.Buffer
		if code := Execute([]string{"ns", tc.arg}, strings.NewReader(""), &out, &stderr); code != 1 ||
			out.Len() != 0 || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("ns %q: exit %d, stdout %q, stderr %q; want %q", tc.arg, code, &out, &stderr, tc.want)
		}
	}
}
