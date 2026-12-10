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
	"github.com/hzhq1255/kubenav/internal/commands/activation"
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
	// ID 为重复字符；单靠隐藏 ID 不能命中。
	if _, err := drivePicker(t, rows, append(typedRunes("aaaaaaaa"), pickerKey(tcell.KeyEnter), pickerKey(tcell.KeyEscape))...); !errors.Is(err, errCancelled) {
		t.Errorf("内置选择器不应按隐藏 ID 命中: %v", err)
	}
}

func TestPickerSearchCoversDisplayedColumns(t *testing.T) {
	rows := []directory.Item{
		{Entry: catalog.Entry{Name: "prod", ID: strings.Repeat("a", 32), Context: "ctx-prod"},
			Server: "https://10.10.101.41:6443", User: "operator-a", Namespace: "apps"},
		{Entry: catalog.Entry{Name: "stage", ID: strings.Repeat("b", 32), Context: "ctx-stage"},
			Server: "https://10.10.101.57:6443", User: "operator-b", Namespace: "staging"},
	}
	for _, tc := range []struct {
		query string
		want  int
	}{
		{"10.10.101.41", 0},
		{"ctx-stage", 1},
		{"operator-b", 1},
		{"staging", 1},
		{"10.10 operator-a", 0},
		{"PROD 10.10", 0},
	} {
		t.Run(tc.query, func(t *testing.T) {
			got, err := drivePicker(t, rows, append(typedRunes(tc.query), pickerKey(tcell.KeyEnter))...)
			if err != nil || got.ID != rows[tc.want].ID {
				t.Fatalf("按 %q 过滤应选中第 %d 项: ID=%q, err=%v", tc.query, tc.want+1, got.ID, err)
			}
		})
	}
}

// typedRunes 把一段文字拆成逐字符按键，模拟真实输入。
func typedRunes(text string) []tcell.Event {
	events := make([]tcell.Event, 0, len(text))
	for _, r := range text {
		events = append(events, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	return events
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
	rows := pickerRows(12)
	var frames []string
	_, err := drivePickerRecording(t, rows, func(frame string) { frames = append(frames, frame) },
		pickerKey(tcell.KeyDown), pickerKey(tcell.KeyEscape))
	if !errors.Is(err, errCancelled) || len(frames) < 2 {
		t.Fatalf("选择器未画出移动前后的画面: %d 帧, err=%v", len(frames), err)
	}
	first, last := frames[0], frames[len(frames)-1]
	if strings.Contains(first, "Select: ") || strings.Contains(last, "Select: ") ||
		!strings.Contains(first, "›  "+rows[0].Name) || !strings.Contains(last, "›  "+rows[1].Name) {
		t.Errorf("仅列表中的标记应随选择移动:\n%s\n%s", first, last)
	}
	if !strings.Contains(first, rows[0].Name) || !strings.Contains(first, rows[9].Name) ||
		strings.Contains(first, rows[10].Name) || strings.Contains(first, rows[0].ID) {
		t.Errorf("初始列表应显示前十个名称，不显示完整 ID:\n%s", first)
	}
	if !strings.Contains(first, rows[0].Namespace) || strings.Contains(first, rows[1].Namespace) ||
		!strings.Contains(last, rows[1].Namespace) || strings.Contains(last, rows[0].Namespace) {
		t.Errorf("详情未随选择更新:\n%s\n%s", first, last)
	}
	if !strings.Contains(first, "↓    "+rows[9].Name) || strings.Contains(first, "↑    ") {
		t.Errorf("首屏仅应标记下方还有候选:\n%s", first)
	}
	var paged string
	got, err := drivePickerRecording(t, rows, func(frame string) { paged = frame },
		pickerKey(tcell.KeyPgDn), pickerKey(tcell.KeyEnter))
	if err != nil || got.ID != rows[10].ID {
		t.Errorf("PgDn 应前进一个可见页: ID=%q, err=%v", got.ID, err)
	}
	if !strings.Contains(paged, "↑    "+rows[1].Name) || !strings.Contains(paged, "↓ ›  "+rows[10].Name) {
		t.Errorf("翻页后应继续显示正确的溢出方向:\n%s", paged)
	}
}

func TestPickerStylesNamesForReadability(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(40, 12)
	rows := []directory.Item{
		{Entry: catalog.Entry{Name: "alpha"}, Server: "https://west.invalid"},
		{Entry: catalog.Entry{Name: "beta"}, Server: "https://east.invalid"},
	}
	view := selectorView{Box: tview.NewBox(), lang: english, rows: rows}
	view.SetRect(0, 0, 40, 12)
	view.filter("")
	view.Draw(screen)
	assertCell := func(x, y int, wantRune rune, wantColor tcell.Color, wantAttr tcell.AttrMask) {
		t.Helper()
		r, _, style, _ := screen.GetContent(x, y)
		fg, bg, attr := style.Decompose()
		if r != wantRune || fg != wantColor || bg != tcell.ColorDefault || attr != wantAttr {
			t.Errorf("(%d, %d) 得到 %q %v %v %v，期望 %q %v 默认背景 %v", x, y, r, fg, bg, attr, wantRune, wantColor, wantAttr)
		}
	}
	assertCell(5, 2, 'N', tcell.ColorDefault, tcell.AttrBold|tcell.AttrDim)
	assertCell(14, 2, 'A', tcell.ColorDefault, tcell.AttrBold|tcell.AttrDim)
	assertCell(2, 3, '›', tcell.ColorLime, tcell.AttrBold)
	assertCell(5, 3, 'a', tcell.ColorRed, tcell.AttrBold)
	assertCell(12, 3, '│', tcell.ColorDefault, tcell.AttrDim)
	assertCell(14, 3, 'h', tcell.ColorAqua, tcell.AttrBold)
	assertCell(5, 4, 'b', tcell.ColorDefault, tcell.AttrNone)
	assertCell(12, 4, '│', tcell.ColorDefault, tcell.AttrDim)
	assertCell(14, 4, 'h', tcell.ColorDefault, tcell.AttrDim)
	assertCell(0, 5, '─', tcell.ColorDefault, tcell.AttrDim)
	assertCell(12, 5, 'C', tcell.ColorDefault, tcell.AttrBold)
	assertCell(39, 5, '─', tcell.ColorDefault, tcell.AttrDim)
}

func TestPickerAlignsMixedWidthNamesAndLocalizedRule(t *testing.T) {
	long := strings.Repeat("环境", 8)
	rows := []directory.Item{
		{Entry: catalog.Entry{Name: long, Group: "west"}, Server: "https://west.invalid"},
		{Entry: catalog.Entry{Name: "east[red]", Group: "east"}, Server: "http://east.invalid"},
		{Entry: catalog.Entry{Name: "南区", Group: "south"}},
	}
	for locale, lang := range map[string]language{"en": english, "zh-CN": simplifiedChinese} {
		for _, width := range []int{90, 58} {
			t.Run(fmt.Sprintf("%s/%d", locale, width), func(t *testing.T) {
				screen := tcell.NewSimulationScreen("UTF-8")
				if err := screen.Init(); err != nil {
					t.Fatal(err)
				}
				defer screen.Fini()
				screen.SetSize(width, 12)
				view := selectorView{Box: tview.NewBox(), lang: lang, rows: rows}
				view.SetRect(0, 0, width, 12)
				view.filter("")
				view.Draw(screen)
				assertPickerText(t, screen, 5, 2, lang.text("Name"))
				assertPickerText(t, screen, 37, 2, lang.text("API Server"))
				for i, want := range []string{lang.text("API Server"), rows[0].Server, rows[1].Server, "—"} {
					sep, _, _, _ := screen.GetContent(35, i+2)
					if sep != '│' {
						t.Errorf("第 %d 行分隔未对齐: %q", i+1, sep)
					}
					assertPickerText(t, screen, 37, i+2, want)
				}
				if ellipsis, _, _, _ := screen.GetContent(31, 3); ellipsis != '…' {
					t.Errorf("截断的宽字符名称缺少省略号: %q", ellipsis)
				}
				if bracket, _, _, _ := screen.GetContent(9, 4); bracket != '[' {
					t.Errorf("名称中类似样式标签的文字未按原样显示: %q", bracket)
				}
				caption := " " + lang.text("Context details") + " "
				fill := width - cellWidth(caption)
				want := strings.Repeat("─", fill/2) + caption + strings.Repeat("─", fill-fill/2)
				var got strings.Builder
				for x := 0; x < width; {
					r, _, _, cells := screen.GetContent(x, 6)
					got.WriteRune(r)
					x += cells
				}
				if got.String() != want {
					t.Errorf("详情分隔线未占满宽度：\n得到 %q\n期望 %q", got.String(), want)
				}
				nameLabel := lang.text("Name")
				if first, _, _, _ := screen.GetContent(0, 7); first != []rune(nameLabel)[0] {
					t.Errorf("详情未显示被截断的名称: %q", first)
				}
			})
		}
	}
}

func TestPickerTableAlignsLocalizedHeadersAndValues(t *testing.T) {
	rows := []directory.Item{
		{
			Entry:  catalog.Entry{ID: "a", Name: strings.Repeat("环境", 14), Group: "小组", Tags: []string{"蓝色", "[red]"}, Context: "原上下文"},
			Server: "https://" + strings.Repeat("a", 80), User: "ref\nadmin", Namespace: "开发区",
		},
		{Entry: catalog.Entry{ID: "b", Name: "east[red]"}},
	}
	for _, tt := range []struct {
		width, nameWidth, serverWidth int
		headersEN, headersZH          []string
		positions                     []int
	}{
		{120, 26, 43,
			[]string{"*", "Name", "Group", "API Server", "Context"},
			[]string{"*", "名称", "分组", "API 地址", "上下文"},
			[]int{4, 7, 35, 51, 96}},
		{200, 30, 50,
			[]string{"*", "Name", "Group", "Tags", "API Server", "Context", "User ref", "Namespace"},
			[]string{"*", "名称", "分组", "标签", "API 地址", "上下文", "用户引用", "命名空间"},
			[]int{4, 7, 39, 56, 74, 126, 156, 179}},
	} {
		for locale, lang := range map[string]language{"en": english, "zh-CN": simplifiedChinese} {
			t.Run(fmt.Sprintf("%s/%d", locale, tt.width), func(t *testing.T) {
				screen := tcell.NewSimulationScreen("UTF-8")
				if err := screen.Init(); err != nil {
					t.Fatal(err)
				}
				defer screen.Fini()
				screen.SetSize(tt.width, 12)
				view := selectorView{Box: tview.NewBox(), lang: lang, rows: rows, defaultID: rows[1].ID}
				view.SetRect(0, 0, tt.width, 12)
				view.filter("")
				view.Draw(screen)
				headers := tt.headersEN
				if lang == simplifiedChinese {
					headers = tt.headersZH
				}
				name := strings.Repeat("环境", (tt.nameWidth-1)/4) + "…"
				server := rows[0].Server[:tt.serverWidth-1] + "…"
				values := []string{" ", name, "小组", server, "原上下文"}
				if tt.width == 200 {
					values = []string{" ", name, "小组", "蓝色, [red]", server, "原上下文", "ref�admin", "开发区"}
				}
				for i, x := range tt.positions {
					assertPickerText(t, screen, x, 2, headers[i])
					_, _, style, _ := screen.GetContent(x, 2)
					if fg, bg, attr := style.Decompose(); fg != tcell.ColorDefault || bg != tcell.ColorDefault ||
						attr != tcell.AttrBold|tcell.AttrDim {
						t.Errorf("表头的样式不正确: %q %v %v %v", headers[i], fg, bg, attr)
					}
					assertPickerText(t, screen, x, 3, values[i])
					other := "—"
					if i == 0 {
						other = "*"
					} else if i == 1 {
						other = rows[1].Name
					}
					assertPickerText(t, screen, x, 4, other)
				}
				assertPickerText(t, screen, 2, 3, "›")
				assertPickerText(t, screen, 2, 4, " ")
				assertPickerText(t, screen, 0, 5, strings.Repeat(" ", tt.width))
				for x, color := range map[int]tcell.Color{tt.positions[1]: tcell.ColorRed, tt.positions[2]: tcell.ColorAqua} {
					_, _, style, _ := screen.GetContent(x, 3)
					if fg, bg, attr := style.Decompose(); fg != color || bg != tcell.ColorDefault || attr != tcell.AttrBold {
						t.Errorf("选中行 (%d) 的样式不正确: %v %v %v", x, fg, bg, attr)
					}
				}
			})
		}
	}
}

func TestPickerTableBreakpointsAndPaging(t *testing.T) {
	rows := pickerRows(55)
	for _, width := range []int{109, 110, 139, 140} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			screen := tcell.NewSimulationScreen("UTF-8")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(width, 50)
			view := selectorView{Box: tview.NewBox(), lang: english, rows: rows}
			view.SetRect(0, 0, width, 50)
			view.filter("")
			view.Draw(screen)
			if width == 109 {
				if view.pageSize != 10 {
					t.Errorf("窄屏分页得到 %d 行，期望 10", view.pageSize)
				}
				assertPickerText(t, screen, 0, 12, "↓")
				assertPickerText(t, screen, width-1, 13, "─")
				return
			}
			if view.pageSize != 46 {
				t.Errorf("表格分页得到 %d 行，期望 46", view.pageSize)
			}
			assertPickerText(t, screen, 4, 2, "*")
			assertPickerText(t, screen, 0, 48, "↓")
			assertPickerText(t, screen, 7, 48, "context-46")
			assertPickerText(t, screen, 0, 49, strings.Repeat(" ", width))
			header := pickerText(screen, 0, 2, width)
			for _, column := range []string{"Tags", "User ref", "Namespace"} {
				if strings.Contains(header, column) != (width == 140) {
					t.Errorf("表头的扩展列 %q 不符合宽度: %q", column, header)
				}
			}
			view.move(view.pageSize)
			screen.Clear()
			view.Draw(screen)
			assertPickerText(t, screen, 0, 3, "↑")
			assertPickerText(t, screen, 0, 48, "↓")
			assertPickerText(t, screen, 2, 48, "›")
			assertPickerText(t, screen, 7, 48, "context-47")
		})
	}
}

func assertPickerText(t *testing.T, screen tcell.Screen, x, y int, want string) {
	t.Helper()
	if got := pickerText(screen, x, y, cellWidth(want)); got != want {
		t.Errorf("(%d, %d) 得到 %q，期望 %q", x, y, got, want)
	}
}

func pickerText(screen tcell.Screen, x, y, width int) string {
	var text strings.Builder
	for end := x + width; x < end; {
		r, combining, _, cells := screen.GetContent(x, y)
		text.WriteRune(r)
		text.WriteString(string(combining))
		x += max(1, cells)
	}
	return text.String()
}

func TestPickerResizesAndRepaints(t *testing.T) {
	rows := pickerRows(55)
	screen := &pickerScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), width: 200, height: 50}
	var frames []string
	screen.capture = func(frame string) {
		frames = append(frames, frame)
		switch len(frames) {
		case 1:
			screen.SetSize(120, 30)
			_ = screen.PostEvent(tcell.NewEventResize(120, 30))
		case 2:
			screen.SetSize(70, 20)
			_ = screen.PostEvent(tcell.NewEventResize(70, 20))
		case 3:
			screen.SetSize(200, 50)
			_ = screen.PostEvent(tcell.NewEventResize(200, 50))
		case 4:
			_ = screen.PostEvent(pickerKey(tcell.KeyPgDn))
		case 5:
			_ = screen.PostEvent(pickerKey(tcell.KeyEnter))
		}
	}
	got, err := runPicker(t, rows, screen)
	if err != nil || got.ID != rows[46].ID {
		t.Errorf("恢复宽屏后 PgDn 应前进 46 行: ID=%q, err=%v", got.ID, err)
	}
	if len(frames) < 4 {
		t.Fatalf("未捕获完整的宽 → 中 → 窄 → 宽重绘：%d 帧", len(frames))
	}
	wide := strings.Split(frames[0], "\n")
	if len(wide) != 51 || !strings.Contains(wide[2], "Namespace") || !strings.Contains(wide[48], "context-46") {
		t.Errorf("首帧未绘制完整的宽屏表格")
	}
	medium := strings.Split(frames[1], "\n")
	if len(medium) != 31 || !strings.HasSuffix(strings.TrimSpace(medium[2]), "Context") ||
		!strings.Contains(medium[28], "context-26") || strings.Contains(frames[1], "team-") {
		t.Errorf("中屏只应保留四个数据列，不应残留命名空间:\n%s", frames[1])
	}
	narrow := strings.Split(frames[2], "\n")
	if len(narrow) != 21 || !strings.Contains(narrow[2], "│ API Server") ||
		!strings.Contains(narrow[13], "─ Context details ─") || strings.TrimSpace(narrow[15]) != "" ||
		strings.Contains(frames[2], rows[10].Name) {
		t.Errorf("缩窄后应只留下十项和下方详情，不能残留宽屏内容:\n%s", frames[2])
	}
	if frames[0] != frames[3] {
		t.Error("恢复宽屏后应与初始帧完全一致")
	}
}

func pickerRows(count int) []directory.Item {
	rows := make([]directory.Item, count)
	for i := range rows {
		rows[i] = directory.Item{
			Entry:     catalog.Entry{ID: fmt.Sprintf("%032x", i+1), Name: fmt.Sprintf("context-%02d", i+1)},
			Namespace: fmt.Sprintf("team-%02d", i+1),
		}
	}
	return rows
}

func pickerKey(key tcell.Key) tcell.Event {
	return tcell.NewEventKey(key, 0, tcell.ModNone)
}

// 首帧画完后投递按键，避免异步初始化时丢失测试事件。
type pickerScreen struct {
	tcell.SimulationScreen
	width, height int
	events        []tcell.Event
	capture       func(string)
}

func (s *pickerScreen) Init() error {
	if err := s.SimulationScreen.Init(); err != nil {
		return err
	}
	if s.width > 0 {
		s.SetSize(s.width, s.height)
	}
	return nil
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
	// 每个绘制帧只投递一个按键，避免超过模拟屏幕事件队列容量。
	if len(s.events) > 0 {
		_ = s.PostEvent(s.events[0])
		s.events = s.events[1:]
	}
}

func drivePicker(t *testing.T, rows []directory.Item, events ...tcell.Event) (directory.Item, error) {
	t.Helper()
	return drivePickerRecording(t, rows, nil, events...)
}

func drivePickerRecording(t *testing.T, rows []directory.Item, capture func(string), events ...tcell.Event) (directory.Item, error) {
	t.Helper()
	screen := &pickerScreen{SimulationScreen: tcell.NewSimulationScreen("UTF-8"), events: events, capture: capture}
	return runPicker(t, rows, screen)
}

type pickerEnvironment struct{ activation.Environment }

func (pickerEnvironment) DefaultID() string { return "" }

func runPicker(t *testing.T, rows []directory.Item, screen *pickerScreen) (directory.Item, error) {
	t.Helper()
	type result struct {
		item directory.Item
		err  error
	}
	done := make(chan result, 1)
	go func() {
		item, err := (app{lang: english, environment: pickerEnvironment{}}).chooseOnScreen(screen, rows, "Choose a context")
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
