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
)

type uiDriver struct {
	t      *testing.T
	ui     *terminalUI
	screen tcell.SimulationScreen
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
			for i, cell := range cells {
				if i > 0 && i%width == 0 {
					output.WriteByte('\n')
				}
				for _, value := range cell.Runes {
					output.WriteRune(value)
				}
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

	a := app{home: env.home, store: env.store}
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
	d := uiDriver{t, ui, sim}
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

	ui.screen.QueueUpdate(func() { sim.SetSize(55, 18) })
	d.post(tcell.NewEventResize(55, 18))
	d.expect("KSwitch", "Selected context", "bootstrap")
	if err := sim.PostEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	stopped = true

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
