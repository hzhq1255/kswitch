package terminal

import (
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/library"
	"github.com/rivo/tview"
)

func testApp(env sandbox, lang language) app {
	a := newApp(env.home, env.store)
	a.lang = lang
	return a
}

type uiDriver struct {
	t      *testing.T
	ui     *terminalUI
	screen tcell.SimulationScreen
}

func startTestUI(t *testing.T, a app) (uiDriver, func()) {
	t.Helper()
	ui, err := newTerminalUI(a)
	if err != nil {
		t.Fatal(err)
	}
	sim := tcell.NewSimulationScreen("UTF-8")
	ui.screen.SetScreen(sim)
	sim.SetSize(120, 34)
	finished := make(chan error, 1)
	go func() { finished <- ui.screen.Run() }()
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			ui.screen.Stop()
			<-finished
		}
	})
	quit := func() {
		t.Helper()
		ui.screen.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
		err := <-finished
		stopped = true
		if err != nil {
			t.Fatal(err)
		}
	}
	return uiDriver{t, ui, sim}, quit
}

func (d uiDriver) press(keys ...tcell.Key) {
	d.t.Helper()
	for _, key := range keys {
		d.post(tcell.NewEventKey(key, 0, tcell.ModNone))
	}
}

func (d uiDriver) typeText(text string) {
	d.t.Helper()
	for _, r := range text {
		d.post(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
}

func (d uiDriver) post(event tcell.Event) {
	d.t.Helper()
	d.ui.screen.QueueEvent(event)
}

func (d uiDriver) expect(parts ...string) {
	d.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var output strings.Builder
		d.ui.screen.QueueUpdate(func() {
			cells, width, _ := d.screen.GetContents()
			for i := 0; i < len(cells); {
				if i > 0 && i%width == 0 {
					output.WriteByte('\n')
				}
				text := string(cells[i].Runes)
				output.WriteString(text)
				// 宽字符占两个终端单元格。第二格可能残留旧的模拟数据，但用户看不到。
				i += max(1, tview.TaggedStringWidth(text))
			}
		})
		all := true
		for _, part := range parts {
			all = all && strings.Contains(output.String(), part)
		}
		if all {
			return
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("waiting for %q; screen:\n%s", parts, output.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFullscreenTUIAndCLIShareManagementOperations(t *testing.T) {
	env := isolate(t)
	bootstrap := filepath.Join(env.home, "bootstrap.yaml")
	put(t, bootstrap, config("https://switch.example.invalid", "test-bootstrap"))
	invoke(t, "y\n", "import", "--no-edit", bootstrap)
	source := filepath.Join(env.home, "source with spaces.yaml")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			fmt.Fprint(w, `{"gitVersion":"v1.34.0"}`)
		} else {
			w.WriteHeader(201)
			fmt.Fprint(w, `{"kind":"SelfSubjectReview","status":{"userInfo":{"username":"test-user"}}}`)
		}
	}))
	defer server.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	data := strings.Replace(config(server.URL, "test-tui"), "}\nusers:", ", certificate-authority-data: "+ca+"}\nusers:", 1)
	put(t, source, data+"- name: another\n  context: {cluster: cluster, user: operator}\n")

	d, quit := startTestUI(t, testApp(env, english))
	d.expect("KubeNav", "Actions", "Selected context", "bootstrap")

	// 从侧栏打开导入，选择来源，再用方向键和空格选择上下文；全程不输入命令。
	d.press(tcell.KeyLeft, tcell.KeyDown, tcell.KeyEnter)
	d.expect("Import source", "Local kubeconfig file")
	d.press(tcell.KeyEnter)
	d.expect("Local kubeconfig path")
	d.typeText(source)
	d.press(tcell.KeyEnter)
	d.expect("Select contexts", "✓", "another")
	d.press(tcell.KeyUp)
	d.typeText(" ")
	d.press(tcell.KeyDown)
	d.typeText(" ")
	d.press(tcell.KeyEnter)
	d.expect("Management info", "another")
	d.press(tcell.KeyCtrlU)
	d.typeText("Lab entry")
	d.press(tcell.KeyTab)
	d.typeText("team")
	d.press(tcell.KeyTab)
	d.typeText("west")
	d.press(tcell.KeyTab)
	d.typeText("from TUI")
	d.press(tcell.KeyTab, tcell.KeyEnter)
	d.expect("Import preview", "add: Lab entry", "Cancel", "Write the previewed changes")
	d.press(tcell.KeyDown, tcell.KeyEnter)
	d.expect("Saved 1 entries", "Lab entry")
	d.press(tcell.KeyEscape)

	// 搜索、编辑元数据、探测、切换默认配置，再检查详情。
	d.typeText("/")
	d.expect("Search names, groups and tags")
	d.typeText("west")
	d.press(tcell.KeyEnter)
	d.expect("1/2 contexts", "Lab entry")
	d.typeText("e")
	d.expect("Management info", "from TUI")
	d.press(tcell.KeyCtrlU)
	d.typeText("Renamed")
	d.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	d.expect("Save management info", "Cancel")
	d.typeText("y")
	d.expect("Done.", "Renamed")
	d.press(tcell.KeyEscape)
	d.typeText("p")
	d.expect("NAME", "K8S VERSION", "SERVICE", "IDENTITY", "REVIEW API", "v1.34.0", "available", "identity verified", "v1:201")
	d.press(tcell.KeyEscape)
	d.typeText("u")
	d.expect("Global default: Renamed")
	d.press(tcell.KeyEscape, tcell.KeyEnter)
	d.expect("Context details", "Cluster: cluster")
	d.press(tcell.KeyEscape)

	bundle := filepath.Join(env.home, "backup bundle.tar.gz")
	restored := filepath.Join(env.home, "alternate library")
	d.typeText("b")
	d.expect("Backup output path")
	d.typeText(bundle)
	d.press(tcell.KeyEnter)
	d.expect("Backup saved")
	d.press(tcell.KeyEscape)
	previewRestore := func() {
		d.typeText("r")
		d.expect("Backup input path")
		d.typeText(bundle)
		d.press(tcell.KeyEnter)
		d.expect("Destination library")
		d.typeText(restored)
		d.press(tcell.KeyEnter)
		d.expect("Restore preview", "Entries: 2", "Cancel")
	}
	previewRestore()
	d.press(tcell.KeyEnter)
	d.expect("/ Search")
	if _, err := os.Stat(restored); !os.IsNotExist(err) {
		t.Fatalf("cancelling at the restore preview published the library: %v", err)
	}
	previewRestore()
	d.typeText("y")
	d.expect("Restored library")
	d.press(tcell.KeyEscape)

	d.typeText("d")
	d.expect("global default; switch it before deleting")
	d.press(tcell.KeyEscape)
	d.typeText("x")
	d.press(tcell.KeyUp)
	d.typeText("u")
	d.expect("Global default: bootstrap")
	d.press(tcell.KeyEscape, tcell.KeyDown)
	d.typeText("d")
	d.expect("Delete Renamed", "Global default: not referenced", "Delete this entry", "Cancel")
	d.press(tcell.KeyEnter) // 默认选中「取消」。
	d.expect("2/2 contexts", "Renamed")
	d.typeText("d")
	d.expect("Delete this entry", "Cancel")
	d.typeText("y")
	d.expect("Done.", "1/1 contexts")
	d.press(tcell.KeyEscape)

	d.ui.screen.QueueUpdate(func() { d.screen.SetSize(55, 18) })
	d.post(tcell.NewEventResize(55, 18))
	d.expect("KubeNav", "Selected context", "bootstrap")
	quit()

	original := invoke(t, "", "ls")
	if strings.Contains(original, "Renamed") || !strings.Contains(original, "bootstrap") {
		t.Fatalf("CLI did not see TUI deletion:\n%s", original)
	}
	store, err := library.New(restored)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries(t, store) {
		if entry.Name == "Renamed" && entry.Context == "another" && entry.Description == "from TUI" &&
			entry.Probe.Version == "v1.34.0" {
			return
		}
	}
	t.Fatal("restored catalog did not contain the TUI edit and probe")
}

func TestTUIImportAndSourceRefreshWaitForConfirmation(t *testing.T) {
	env := isolate(t)
	source := filepath.Join(env.home, "source.yaml")
	put(t, source, config("https://before.example.invalid", "test-before"))
	invoke(t, "y\n", "import", "--no-edit", "--name", "Existing entry", source)
	original := entries(t, env.store)[0]
	candidate := filepath.Join(env.home, "candidate.yaml")
	put(t, candidate, config("https://other.example.invalid", "test-other"))

	d, quit := startTestUI(t, testApp(env, english))
	d.expect("Existing entry")
	d.typeText("a")
	d.expect("Import source")
	d.press(tcell.KeyEnter)
	d.expect("Local kubeconfig path")
	d.typeText(candidate)
	d.press(tcell.KeyEnter)
	d.expect("Management info", "candidate")
	d.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	d.expect("Import preview", "add: candidate", "Cancel")
	d.press(tcell.KeyEnter)
	d.expect("/ Search")
	if got := entries(t, env.store); len(got) != 1 || got[0].ID != original.ID {
		t.Fatalf("import cancellation did not preserve the original catalog")
	}

	put(t, source, config("https://after.example.invalid", "test-after"))
	d.typeText("R")
	d.expect("Import preview", "refresh: Existing entry", "https://after.example.invalid", "Cancel")
	d.press(tcell.KeyEscape)
	d.expect("/ Search")
	if got := entries(t, env.store)[0]; got.Digest != original.Digest {
		t.Fatal("refresh changed the configuration before confirmation")
	}
	d.typeText("R")
	d.expect("Import preview", "refresh: Existing entry", "Write the previewed changes")
	d.press(tcell.KeyDown, tcell.KeyEnter)
	d.expect("Saved 1 entries")
	d.press(tcell.KeyEscape)
	quit()
	if got := entries(t, env.store); len(got) != 1 || got[0].ID != original.ID ||
		got[0].Digest == original.Digest || got[0].Name != original.Name {
		t.Fatal("confirmed refresh did not replace only the selected entry's configuration")
	}
}

func TestTUIProbeCancellationReachesRequest(t *testing.T) {
	env := isolate(t)
	started, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		close(started)
		select {
		case <-r.Context().Done():
			close(cancelled)
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	source := filepath.Join(env.home, "probe.yaml")
	put(t, source, config(server.URL, "test-cancelled-probe"))
	invoke(t, "y\n", "import", "--no-edit", source)

	d, quit := startTestUI(t, testApp(env, english))
	d.expect("not probed")
	d.typeText("P")
	d.expect("Esc Cancel operation")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("probe request did not start")
	}
	d.press(tcell.KeyCtrlC)
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("probe request did not receive cancellation")
	}
	d.expect("/ Search", "not probed")
	quit()
	if got := entries(t, env.store)[0]; !got.Probe.Time.IsZero() {
		t.Fatal("cancelled probe was persisted")
	}
}

func TestTUISSHImportCancellationStopsRead(t *testing.T) {
	env := isolate(t)
	source := filepath.Join(env.home, "input.yaml")
	put(t, source, strings.Replace(config("https://other.example.invalid", "test-remote"),
		`token: "test-remote"`, `tokenFile: token.txt`, 1))
	bin := filepath.Join(env.home, "bin")
	ssh := filepath.Join(bin, "ssh")
	put(t, ssh, `#!/bin/sh
case "$*" in
  *token.txt*) : > "$SSH_STARTED"; exec /bin/sleep 30 ;;
  *) exec /bin/cat "$SSH_SOURCE" ;;
esac
`)
	if err := os.Chmod(ssh, 0700); err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(env.home, "ssh-started")
	t.Setenv("PATH", bin)
	t.Setenv("SSH_SOURCE", source)
	t.Setenv("SSH_STARTED", started)

	d, quit := startTestUI(t, testApp(env, english))
	d.expect("The library is empty")
	d.typeText("a")
	d.expect("Import source", "SSH host")
	d.press(tcell.KeyDown, tcell.KeyDown, tcell.KeyEnter)
	d.expect("SSH alias")
	d.typeText("mock-ssh")
	d.press(tcell.KeyEnter)
	d.expect("Remote kubeconfig path")
	d.press(tcell.KeyEnter)
	d.expect("Esc Cancel operation")
	for deadline := time.Now().Add(3 * time.Second); ; {
		if _, err := os.Stat(started); err == nil {
			break
		} else if !os.IsNotExist(err) || time.Now().After(deadline) {
			t.Fatalf("SSH did not start reading the reference: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	d.press(tcell.KeyEscape)
	d.expect("/ Search", "The library is empty")
	quit()
	if got := entries(t, env.store); len(got) != 0 {
		t.Fatal("cancelled SSH import wrote to the library")
	}
}

func TestChineseTUILocalizesWorkflowAndPreservesData(t *testing.T) {
	env := isolate(t)
	put(t, env.settingsPath, defaultSettings)
	lang, err := loadLanguage(filepath.Dir(env.settingsPath))
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(env.home, "Backup.yaml")
	put(t, source, config("https://demo.example.invalid", "test-chinese"))
	d, quit := startTestUI(t, testApp(env, lang))
	d.expect("Kubernetes 配置库", "环境列表", "配置库为空")
	d.typeText("a")
	d.expect("导入来源", "本地 kubeconfig 文件", "SSH 主机")
	d.press(tcell.KeyEnter)
	d.expect("本地 kubeconfig 路径")
	d.typeText(source)
	d.press(tcell.KeyEnter)
	d.expect("管理信息", "名称", "描述")
	d.press(tcell.KeyTab)
	d.typeText("研发")
	d.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	d.expect("导入预览", "新增: Backup", "写入预览中的变更", "取消")
	d.press(tcell.KeyDown, tcell.KeyEnter)
	d.expect("已保存 1 个条目", "研发", "未探测")
	d.press(tcell.KeyEscape)
	d.typeText("s")
	d.expect("按探测状态筛选", "全部状态", "未探测", "服务可用", "认证失败",
		"服务响应无效", "服务返回意外 HTTP 状态", "身份检查接口不可用")
	d.press(tcell.KeyDown, tcell.KeyEnter)
	d.expect("1/1 个环境", "探测：未探测", "Backup")
	d.press(tcell.KeyEnter)
	d.expect("环境详情", "集群引用：cluster", "本地文件")
	d.press(tcell.KeyEscape)
	quit()

	if got := invoke(t, "", "ls", "--status", "not probed"); !strings.Contains(got, "Backup") ||
		!strings.Contains(got, "研发") || !strings.Contains(got, "未探测") {
		t.Fatalf("localized UI altered stored data or CLI formatting:\n%s", got)
	}
}
