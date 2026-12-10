package terminal

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type fakeTTY struct{ bytes.Buffer }

func (*fakeTTY) isTTY() bool { return true }

func allowTerminalColor(t *testing.T) {
	t.Helper()
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
}

func TestColorEnabled(t *testing.T) {
	allowTerminalColor(t)
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	tty := &fakeTTY{}
	for _, tt := range []struct {
		name   string
		out    io.Writer
		key    string
		value  string
		enable bool
	}{
		{name: "终端", out: tty, enable: true},
		{name: "重定向", out: write},
		{name: "缓冲区", out: &bytes.Buffer{}},
		{name: "TUI 表格", out: tableOutput{Writer: tty, width: 80}},
		{name: "NO_COLOR", out: tty, key: "NO_COLOR", value: "1"},
		{name: "NO_COLOR 为空", out: tty, key: "NO_COLOR"},
		{name: "TERM=dumb", out: tty, key: "TERM", value: "dumb"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.key != "" {
				t.Setenv(tt.key, tt.value)
			}
			if got := colorEnabled(tt.out); got != tt.enable {
				t.Errorf("colorEnabled = %t, want %t", got, tt.enable)
			}
		})
	}
}

func TestStyledBoxTableKeepsPlainLayout(t *testing.T) {
	stripSGR := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	headings := []string{"名称", "状态"}
	rows := [][]string{{"生产集群", "需要外部认证"}}
	for _, tt := range []struct {
		name  string
		width int
	}{{"宽屏", 80}, {"窄屏", 18}} {
		t.Run(tt.name, func(t *testing.T) {
			var plain, styled bytes.Buffer
			writeBoxTable(tableOutput{Writer: &plain, width: tt.width}, headings, rows)
			writeBoxTable(tableOutput{Writer: &styled, width: tt.width}, headings, rows, func(row, column int, value string) string {
				if row == 0 && column == 1 && value == rows[row][column] {
					return "\x1b[31m"
				}
				return ""
			})
			got := styled.String()
			if !strings.HasPrefix(got, "\x1b[2m┌") || !strings.Contains(got, "\x1b[2m│\x1b[0m") ||
				!strings.Contains(got, "\x1b[1m") || !strings.Contains(got, "\x1b[31m") {
				t.Fatalf("表格缺少边框、表头或单元格样式：%q", got)
			}
			if tt.width == 18 && strings.Count(got, "\x1b[31m") != 2 {
				t.Fatalf("状态折行后每行应保留颜色：%q", got)
			}
			normalized := stripSGR.ReplaceAllString(got, "")
			if normalized != plain.String() {
				t.Fatalf("样式改变了表格布局：\n%s\n期望：\n%s", normalized, plain.String())
			}
			lines := strings.Split(strings.TrimSuffix(normalized, "\n"), "\n")
			for _, line := range lines[1:] {
				if cellWidth(line) != cellWidth(lines[0]) {
					t.Errorf("表格未按终端字格对齐：%q", line)
				}
			}
		})
	}
}

func TestNarrowBoxTableKeepsCompleteValues(t *testing.T) {
	const width = 52
	const id = "0123456789abcdef0123456789abcdef"
	const api = "v1:404 → v1beta1:404 → v1alpha1:201"
	var out bytes.Buffer
	writeBoxTable(tableOutput{Writer: &out, width: width},
		[]string{"全局默认", "ID", "名称", "K8S VERSION (LAST)", "检查接口"},
		[][]string{{"*", id, "生产集群", "v1.34.2", api}})
	value := out.String()
	var right strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(value, "\n"), "\n") {
		if got := cellWidth(line); got != width {
			t.Fatalf("窄屏表格宽度应一致且不超过 %d，得到 %d：%q", width, got, line)
		}
		if strings.HasPrefix(line, "│") {
			right.WriteString(strings.TrimSpace(strings.Split(line, "│")[2]))
		}
	}
	if !strings.Contains(value, id) || !strings.Contains(value, "生产集群") ||
		!strings.Contains(strings.ReplaceAll(right.String(), " ", ""), strings.ReplaceAll(api, " ", "")) {
		t.Fatalf("折行后仍应显示完整 ID、中文名称和接口诊断：\n%s", value)
	}
}

func TestCatalogTableMarksGlobalDefaultNotSession(t *testing.T) {
	env := isolate(t)
	for _, fixture := range []struct{ name, server string }{
		{"生产", "https://prod.example.invalid"},
		{"staging", "https://staging.example.invalid"},
	} {
		source := filepath.Join(env.home, fixture.name+".yaml")
		put(t, source, config(fixture.server, "test-only"))
		invoke(t, "y\n", "import", "--no-edit", "--name", fixture.name, source)
	}
	invoke(t, "", "use", "生产")
	session := strings.TrimSpace(invoke(t, "", "-e", "staging"))
	t.Setenv("KUBECONFIG", session)

	for _, tt := range []struct{ locale, header string }{{"en", "CURRENT"}, {"zh-CN", "全局默认"}} {
		t.Run(tt.locale, func(t *testing.T) {
			put(t, env.settingsPath, `{"language":"`+tt.locale+`"}`)
			out := invoke(t, "", "ls")
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if len(lines) != 6 || !strings.HasPrefix(lines[0], "┌") || !strings.HasPrefix(lines[2], "╞") ||
				!strings.HasPrefix(lines[5], "└") {
				t.Fatalf("目录应带边框：\n%s", out)
			}
			wantWidth := cellWidth(lines[0])
			for _, line := range lines {
				if cellWidth(line) != wantWidth {
					t.Errorf("表格未按终端字格对齐：%q", line)
				}
			}
			for _, line := range []string{lines[1], lines[3], lines[4]} {
				cells := strings.Split(line, "│")
				if len(cells) != 13 {
					t.Fatalf("表格应保留 11 列：%q", line)
				}
				want := ""
				switch strings.TrimSpace(cells[3]) {
				case "生产":
					want = "*"
				case "staging":
				default:
					want = tt.header
				}
				if got := strings.TrimSpace(cells[1]); got != want {
					t.Errorf("当前列为 %q，期望 %q：%q", got, want, line)
				}
			}
			if filtered := invoke(t, "", "ls", "staging"); strings.Contains(filtered, "*") {
				t.Errorf("全局默认不在筛选结果中时不应标记其他行：\n%s", filtered)
			}
		})
	}
}
