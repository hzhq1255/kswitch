package terminal

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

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
