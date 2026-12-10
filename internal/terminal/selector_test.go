package terminal

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/commands/directory"
	"github.com/rivo/tview"
)

func TestSwitchMenuShowsNamesWithoutFullIDs(t *testing.T) {
	env := isolate(t)
	for _, sample := range []struct{ name, server string }{
		{"alpha", "https://alpha.example.invalid"},
		{"beta", "https://beta.example.invalid"},
	} {
		path := filepath.Join(env.home, sample.name+".yaml")
		put(t, path, config(sample.server, "test-token"))
		invoke(t, "y\n", "import", "--no-edit", "--name", sample.name, path)
	}
	rows := entries(t, env.store)
	output, err := attempt("q\n")
	if !errors.Is(err, errCancelled) {
		t.Fatalf("取消切换菜单: %v", err)
	}
	for _, want := range []string{"1. alpha", "2. beta", "https://alpha.example.invalid", "https://beta.example.invalid"} {
		if !strings.Contains(output, want) {
			t.Errorf("切换菜单缺少 %q: %s", want, output)
		}
	}
	for _, row := range rows {
		if strings.Contains(output, row.ID) {
			t.Errorf("切换菜单显示了完整 ID: %s", output)
		}
		if got := invoke(t, "", "use", "-e", row.ID); got != env.store.Path(row.ID)+"\n" {
			t.Errorf("按完整 ID 切换不兼容: %q", got)
		}
		if got := invoke(t, "", "use", "-e", row.Name); got != env.store.Path(row.ID)+"\n" {
			t.Errorf("按名称切换失败: %q", got)
		}
	}
}

func TestPickerKeepsStableIDForIdenticalNames(t *testing.T) {
	rows := []directory.Item{
		{Entry: catalog.Entry{Name: "shared", ID: strings.Repeat("a", 32)}, Server: "https://example.invalid"},
		{Entry: catalog.Entry{Name: "shared", ID: strings.Repeat("b", 32)}, Server: "https://example.invalid"},
	}
	a := app{lang: english}
	labels := a.choiceLabels(rows)
	for i, suffix := range []string{" | #1", " | #2"} {
		if !strings.HasPrefix(labels[i], "shared | https://example.invalid") ||
			!strings.HasSuffix(labels[i], suffix) || strings.Contains(labels[i], rows[i].ID) {
			t.Fatalf("重名条目的编号或显示有误: %q", labels[i])
		}
	}
	got, err := drivePicker(t, rows, pickerKey(tcell.KeyDown), pickerKey(tcell.KeyEnter))
	if err != nil || got.ID != rows[1].ID {
		t.Fatalf("同名条目未按原始选择返回: ID=%q, err=%v", got.ID, err)
	}
}

func TestPickerSearchAndCancel(t *testing.T) {
	rows := []directory.Item{
		{Entry: catalog.Entry{Name: "alpha", ID: strings.Repeat("a", 32)}},
		{Entry: catalog.Entry{Name: "beta", Group: "west", ID: strings.Repeat("b", 32)}},
	}
	got, err := drivePicker(t, rows, tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone), pickerKey(tcell.KeyEnter))
	if err != nil || got.ID != rows[1].ID {
		t.Fatalf("按分组过滤后选错: ID=%q, err=%v", got.ID, err)
	}
	for _, key := range []tcell.Key{tcell.KeyEscape, tcell.KeyCtrlC} {
		_, err := drivePicker(t, rows, tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone), pickerKey(tcell.KeyEnter), pickerKey(key))
		if !errors.Is(err, errCancelled) {
			t.Errorf("无匹配结果时 Enter 不应确认；按键 %v: %v", key, err)
		}
	}
	// beta 只有一个 b；单靠隐藏 ID 不能命中。
	b := tcell.NewEventKey(tcell.KeyRune, 'b', tcell.ModNone)
	if _, err := drivePicker(t, rows, b, b, pickerKey(tcell.KeyEnter), pickerKey(tcell.KeyEscape)); !errors.Is(err, errCancelled) {
		t.Errorf("内置选择器不应按隐藏 ID 命中: %v", err)
	}
}

func TestPickerEditingRestoresResults(t *testing.T) {
	rows := []directory.Item{
		{Entry: catalog.Entry{Name: "alpha", ID: strings.Repeat("a", 32)}},
		{Entry: catalog.Entry{Name: "beta", ID: strings.Repeat("b", 32)}},
	}
	got, err := drivePicker(t, rows,
		tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone),
		pickerKey(tcell.KeyBackspace2),
		pickerKey(tcell.KeyDown),
		pickerKey(tcell.KeyEnter))
	if err != nil || got.ID != rows[1].ID {
		t.Fatalf("删掉无匹配的查询后应恢复列表: ID=%q, err=%v", got.ID, err)
	}
}

func TestPickerRendersCompactListAndUpdatesDetails(t *testing.T) {
	var rows []directory.Item
	for i := 1; i <= 12; i++ {
		rows = append(rows, directory.Item{
			Entry:     catalog.Entry{ID: fmt.Sprintf("%032x", i), Name: fmt.Sprintf("context-%02d", i)},
			Namespace: fmt.Sprintf("team-%02d", i),
		})
	}
	var frames []string
	_, err := drivePickerRecording(t, rows, func(frame string) { frames = append(frames, frame) },
		pickerKey(tcell.KeyDown), pickerKey(tcell.KeyEscape))
	if !errors.Is(err, errCancelled) || len(frames) < 2 {
		t.Fatalf("选择器未画出移动前后的画面: %d 帧, err=%v", len(frames), err)
	}
	first, last := frames[0], frames[len(frames)-1]
	if !strings.Contains(first, "Select: "+rows[0].Name) || !strings.Contains(last, "Select: "+rows[1].Name) {
		t.Errorf("绿色确认提示未随选择更新:\n%s\n%s", first, last)
	}
	if !strings.Contains(first, rows[0].Name) || !strings.Contains(first, rows[9].Name) ||
		strings.Contains(first, rows[10].Name) || strings.Contains(first, rows[0].ID) {
		t.Errorf("初始列表应显示前十个名称，不显示完整 ID:\n%s", first)
	}
	if !strings.Contains(first, rows[0].Namespace) || strings.Contains(first, rows[1].Namespace) ||
		!strings.Contains(last, rows[1].Namespace) || strings.Contains(last, rows[0].Namespace) {
		t.Errorf("详情未随选择更新:\n%s\n%s", first, last)
	}
	got, err := drivePicker(t, rows, pickerKey(tcell.KeyPgDn), pickerKey(tcell.KeyEnter))
	if err != nil || got.ID != rows[10].ID {
		t.Errorf("PgDn 应前进一个可见页: ID=%q, err=%v", got.ID, err)
	}
}

func TestPickerStylesOnlyHighlightedRowBrightly(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(40, 12)
	rows := []directory.Item{
		{Entry: catalog.Entry{Name: "alpha", Group: "west"}},
		{Entry: catalog.Entry{Name: "beta", Group: "east"}},
	}
	a := app{lang: english}
	view := selectorView{Box: tview.NewBox(), lang: english, rows: rows, labels: a.choiceLabels(rows)}
	view.SetRect(0, 0, 40, 12)
	view.filter("")
	view.Draw(screen)
	assertCell := func(x, y int, wantRune rune, wantColor tcell.Color, wantAttr tcell.AttrMask) {
		t.Helper()
		r, _, style, _ := screen.GetContent(x, y)
		fg, _, attr := style.Decompose()
		if r != wantRune || fg != wantColor || attr != wantAttr {
			t.Errorf("(%d, %d) 得到 %q %v %v，期望 %q %v %v", x, y, r, fg, attr, wantRune, wantColor, wantAttr)
		}
	}
	assertCell(2, 2, '›', tcell.ColorLime, tcell.AttrBold)
	assertCell(5, 2, 'a', tcell.ColorRed, tcell.AttrBold)
	assertCell(14, 2, 'w', tcell.ColorAqua, tcell.AttrNone)
	assertCell(5, 3, 'b', tcell.ColorAqua, tcell.AttrDim)
	assertCell(0, 4, 'S', tcell.ColorLime, tcell.AttrBold)
}

func pickerKey(key tcell.Key) tcell.Event {
	return tcell.NewEventKey(key, 0, tcell.ModNone)
}

// 首帧画完后投递按键，避免异步初始化时丢失测试事件。
type pickerScreen struct {
	tcell.SimulationScreen
	events  []tcell.Event
	capture func(string)
}

func (s *pickerScreen) Show() {
	s.SimulationScreen.Show()
	if s.capture != nil {
		cells, width, height := s.GetContents()
		var frame strings.Builder
		for y := 0; y < height; y++ {
			for _, cell := range cells[y*width : (y+1)*width] {
				if len(cell.Runes) == 0 {
					frame.WriteByte(' ')
				} else {
					frame.WriteString(string(cell.Runes))
				}
			}
			frame.WriteByte('\n')
		}
		s.capture(frame.String())
	}
	for _, event := range s.events {
		_ = s.PostEvent(event)
	}
	s.events = nil
}

func drivePicker(t *testing.T, rows []directory.Item, events ...tcell.Event) (directory.Item, error) {
	t.Helper()
	return drivePickerRecording(t, rows, nil, events...)
}

func drivePickerRecording(t *testing.T, rows []directory.Item, capture func(string), events ...tcell.Event) (directory.Item, error) {
	t.Helper()
	screen := &pickerScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), events: events, capture: capture}
	type result struct {
		item directory.Item
		err  error
	}
	done := make(chan result, 1)
	go func() {
		item, err := (app{lang: english}).chooseOnScreen(screen, rows, "Choose a context")
		done <- result{item, err}
	}()
	select {
	case got := <-done:
		return got.item, got.err
	case <-time.After(3 * time.Second):
		_ = screen.PostEvent(pickerKey(tcell.KeyEscape))
		t.Fatal("选择器未响应")
		return directory.Item{}, nil
	}
}
