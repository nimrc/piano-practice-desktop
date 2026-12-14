package app

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/store"
)

// shortcut is one line of the shortcuts window and, with an id, a menu
// command.
type shortcut struct {
	id, label, keys, accel string
}

// The 练习 menu: what the shown page registers in Actions.
var practiceMenu = []shortcut{
	{"start", "开始 / 停止", "空格 或 ⌘↩", "CmdOrCtrl+Return"},
	{"demo", "示范", "⌘D", "CmdOrCtrl+D"},
	{"replay", "回放上一遍", "⌘R", "CmdOrCtrl+R"},
	{"", "", "", ""},
	{"tempo", "慢速 / 原速", "⌘T", "CmdOrCtrl+T"},
	{"faster", "加速", "⌘]", "CmdOrCtrl+]"},
	{"slower", "减速", "⌘[", "CmdOrCtrl+["},
	{"", "", "", ""},
	{"wait", "等待模式", "⌥⌘1", "CmdOrCtrl+Alt+1"},
	{"elastic", "弹性模式", "⌥⌘2", "CmdOrCtrl+Alt+2"},
	{"tempomode", "按速度模式", "⌥⌘3", "CmdOrCtrl+Alt+3"},
	{"left", "练左手", "⇧⌘1", "CmdOrCtrl+Shift+1"},
	{"both", "练双手", "⇧⌘2", "CmdOrCtrl+Shift+2"},
	{"right", "练右手", "⇧⌘3", "CmdOrCtrl+Shift+3"},
	{"", "", "", ""},
	{"prevmeasure", "上一小节", "←", "CmdOrCtrl+Left"},
	{"nextmeasure", "下一小节", "→", "CmdOrCtrl+Right"},
	{"skip", "跳过当前音", "⌘K", "CmdOrCtrl+K"},
	{"loop", "循环小节", "⌘L", "CmdOrCtrl+L"},
	{"hard", "练难点", "⇧⌘L", "CmdOrCtrl+Shift+L"},
	{"", "", "", ""},
	{"prevpiece", "上一首", "⌘↑", "CmdOrCtrl+Up"},
	{"nextpiece", "下一首", "⌘↓", "CmdOrCtrl+Down"},
	{"history", "练习记录…", "⌘Y", "CmdOrCtrl+Y"},
	{"options", "练习选项…", "⌥⌘O", "CmdOrCtrl+Alt+O"},
}

// do runs a menu command on the window's thread.
func (a *App) do(f func()) {
	if a.c != nil {
		a.c.Post(f)
	}
}

func (a *App) action(id string) func(*mygo.MenuItem, *mygo.Window) {
	return func(*mygo.MenuItem, *mygo.Window) {
		a.do(func() {
			if f := a.Actions[id]; f != nil {
				f()
			}
		})
	}
}

func (a *App) zoom(d int) {
	a.UpdateSettings(func(x *store.Settings) {
		if d == 0 {
			x.ScoreZoom = 100
		} else {
			x.ScoreZoom += d
		}
	})
}

// Menu is the menu bar.
func (a *App) Menu() *mygo.Menu {
	sep := &mygo.MenuItem{Type: mygo.MenuItemSeparator}
	page := func(p Page, accel string) *mygo.MenuItem {
		return &mygo.MenuItem{Label: p.Zh(), Accelerator: accel, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.do(func() {
				if p == PageCourse {
					a.navigate("course:" + a.Book.Peek())
				} else {
					a.Page.Set(p)
				}
			})
		}}
	}
	var practice []*mygo.MenuItem
	for _, sc := range practiceMenu {
		if sc.id == "" {
			practice = append(practice, sep)
			continue
		}
		practice = append(practice, &mygo.MenuItem{Label: sc.label, Accelerator: sc.accel, Click: a.action(sc.id)})
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "钢琴练习", Submenu: []*mygo.MenuItem{
			{Label: "关于钢琴练习", Click: func(*mygo.MenuItem, *mygo.Window) { ShowAbout() }},
			sep,
			{Label: "设置…", Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.do(a.OpenSettings) }},
			sep,
			{Role: mygo.RoleServices},
			sep,
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			sep,
			{Role: mygo.RoleQuit},
		}},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{Label: "打开乐谱…", Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) { a.do(a.importScore) }},
			{Label: "导入教程包…", Accelerator: "CmdOrCtrl+Shift+O", Click: func(*mygo.MenuItem, *mygo.Window) { a.do(a.ImportPack) }},
			{Label: "导出上一遍 MIDI…", Accelerator: "CmdOrCtrl+E", Click: a.action("export")},
			sep,
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "显示", Submenu: []*mygo.MenuItem{
			{Label: "显示 / 隐藏侧栏", Accelerator: "CmdOrCtrl+Ctrl+S", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.do(func() { a.SidebarShown.Set(!a.SidebarShown.Peek()) })
			}},
			{Label: "查找曲目", Accelerator: "CmdOrCtrl+F", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.do(func() {
					a.SidebarShown.Set(true)
					a.c.Post(func() {
						if a.searchEl.Valid() {
							a.searchEl.Focus()
						}
					})
				})
			}},
			sep,
			page(PageLive, "CmdOrCtrl+1"),
			page(PageSight, "CmdOrCtrl+2"),
			page(PageScore, "CmdOrCtrl+3"),
			page(PageCourse, "CmdOrCtrl+4"),
			page(PageInterval, "CmdOrCtrl+5"),
			page(PageMetronome, "CmdOrCtrl+6"),
			sep,
			{Label: "放大谱面", Accelerator: "CmdOrCtrl+=", Click: func(*mygo.MenuItem, *mygo.Window) { a.do(func() { a.zoom(10) }) }},
			{Label: "缩小谱面", Accelerator: "CmdOrCtrl+-", Click: func(*mygo.MenuItem, *mygo.Window) { a.do(func() { a.zoom(-10) }) }},
			{Label: "实际大小", Accelerator: "CmdOrCtrl+0", Click: func(*mygo.MenuItem, *mygo.Window) { a.do(func() { a.zoom(0) }) }},
			sep,
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Label: "练习", Submenu: practice},
		{Role: mygo.RoleWindowMenu},
		{Role: mygo.RoleHelp, Label: "帮助", Submenu: []*mygo.MenuItem{
			{Label: "键盘快捷键", Accelerator: "CmdOrCtrl+/", Click: func(*mygo.MenuItem, *mygo.Window) { a.do(a.openShortcuts) }},
		}},
	})
}

var globalShortcuts = []shortcut{
	{"", "设置", "⌘,", ""},
	{"", "打开乐谱（MusicXML / .mxl）", "⌘O", ""},
	{"", "导入教程包（.zip）", "⇧⌘O", ""},
	{"", "导出上一遍 MIDI", "⌘E", ""},
	{"", "查找曲目", "⌘F", ""},
	{"", "显示 / 隐藏侧栏", "⌃⌘S", ""},
	{"", "切换页面", "⌘1 … ⌘6", ""},
	{"", "放大 / 缩小谱面", "⌘+ / ⌘−", ""},
	{"", "电脑键盘弹琴", "A W S E D F T G Y H U J K", ""},
	{"", "电脑键盘换八度", "Z / X", ""},
	{"", "关闭弹窗与气泡", "Esc", ""},
}

func (a *App) openShortcuts() {
	mygo.NewWindow(mygo.WindowOptions{
		Title: "键盘快捷键", Width: 460, Height: 640, StateKey: "shortcuts",
		Content: ui.View(func() {
			a.applyTheme(ui.Current())
			row := func(sc shortcut) {
				ui.Row().Style(s.Gap(12), s.PaddingY(3)).Children(func() {
					ui.Text(sc.label).Style(sBody, s.Grow(1))
					ui.Text(sc.keys).Style(sMuted)
				})
			}
			ui.ScrollView().Style(sFill, s.Background(cCanvas), s.Padding(20, 24), s.Gap(2)).Children(func() {
				ui.Text("通用").Style(sSection)
				for _, sc := range globalShortcuts {
					row(sc)
				}
				ui.Text("练习").Style(sSection, s.PaddingTop(12))
				for _, sc := range practiceMenu {
					if sc.id != "" {
						row(sc)
					}
				}
			})
		}),
	})
}
