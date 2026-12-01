package main

import (
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kswitch/internal/library"
	"github.com/rivo/tview"
)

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
				// A wide glyph owns two terminal cells. The second cell may
				// contain old simulation data and is not visible to the user.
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

	d, quit := startTestUI(t, app{home: env.home, store: env.store, lang: english})
	d.expect("KSwitch", "Actions", "Selected context", "bootstrap")

	// Open Import with the sidebar, choose a source, and move and toggle
	// a context with arrows and Space. No command strings are typed.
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

	// Search, edit metadata, probe, switch the default, then check details.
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
	d.expect("K8s version: v1.34.0")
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
	d.typeText("r")
	d.expect("Backup input path")
	d.typeText(bundle)
	d.press(tcell.KeyEnter)
	d.expect("Destination library")
	d.typeText(restored)
	d.press(tcell.KeyEnter)
	d.expect("Restore preview", "Entries: 2")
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
	d.expect("Delete this entry", "Cancel")
	d.press(tcell.KeyEnter) // Cancellation is selected by default.
	d.expect("2/2 contexts", "Renamed")
	d.typeText("d")
	d.expect("Delete this entry", "Cancel")
	d.typeText("y")
	d.expect("Done.", "1/1 contexts")
	d.press(tcell.KeyEscape)

	d.ui.screen.QueueUpdate(func() { d.screen.SetSize(55, 18) })
	d.post(tcell.NewEventResize(55, 18))
	d.expect("KSwitch", "Selected context", "bootstrap")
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

func TestChineseTUILocalizesWorkflowAndPreservesData(t *testing.T) {
	env := isolate(t)
	put(t, env.settingsPath, defaultSettings)
	lang, err := loadLanguage(filepath.Dir(env.settingsPath))
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(env.home, "Backup.yaml")
	put(t, source, config("https://demo.example.invalid", "test-chinese"))
	d, quit := startTestUI(t, app{home: env.home, store: env.store, lang: lang})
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
	d.expect("按探测状态筛选", "全部状态", "未探测", "认证失败")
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
