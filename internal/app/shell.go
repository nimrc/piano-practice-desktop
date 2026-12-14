package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/course"
	"github.com/nimrc/piano-practice-desktop/internal/store"
)

// sidebarWidth is the navigation column's width.
const sidebarWidth = 268

// choice is a segmented control over a value that is not a signal of int.
func choice(labels []string, get func() int, set func(int)) ui.Element {
	sig := ui.NewSignal(get())
	ui.Watch(get, func(v, _ int) { sig.Set(v) })
	el := ui.Segmented(sig, labels...)
	el.OnChange(func() { set(sig.Peek()) })
	return el.Element
}

// toggle is a switch over a value that is not a signal.
func toggle(label string, get func() bool, set func(bool)) ui.Element {
	sig := ui.NewSignal(get())
	ui.Watch(get, func(v, _ bool) { sig.Set(v) })
	el := ui.Switch(sig, "").Label(label)
	el.OnChange(func() { set(sig.Peek()) })
	return el
}

// stepper is − value + over an int.
func stepper(get func() int, set func(int), lo, hi, step int, format string) {
	ui.Row().Style(sRow).Children(func() {
		ui.Button("−").Tooltip("减小").Style(s.Width(28)).Disabled(func() bool { return get() <= lo }).OnClick(func() { set(max(lo, get()-step)) })
		ui.Text(func() string { return fmt.Sprintf(format, get()) }).Style(sBody, s.MinWidth(52), s.TextAlign(s.Center))
		ui.Button("+").Tooltip("增大").Style(s.Width(28)).Disabled(func() bool { return get() >= hi }).OnClick(func() { set(min(hi, get()+step)) })
	})
}

func settingRow(title, summary string, control func()) {
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.PaddingY(5)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(title).Style(sBody)
			if summary != "" {
				ui.Text(summary).Style(sSmall)
			}
		})
		control()
	})
}

// View is the main window: the sidebar beside the page, the page's
// toolbar in the title bar.
func (a *App) View() {
	c := ui.Current()
	a.c = c
	a.applyTheme(c)
	a.startMidi(c)
	if p := a.SavedPiece(); p != nil {
		a.Piece.Set(p)
		a.Page.Set(PageScore)
	}
	a.installKeys(c)
	// The media keys and Control Center's controls start and stop, and
	// change pieces.
	ui.OnCleanup(mygo.NowPlaying.OnCommand(func(cmd mygo.MediaCommand, _ time.Duration) {
		id := map[mygo.MediaCommand]string{mygo.MediaPlay: "start", mygo.MediaPause: "start", mygo.MediaStop: "start",
			mygo.MediaNext: "nextpiece", mygo.MediaPrevious: "prevpiece"}[cmd]
		a.do(func() {
			if f := a.Actions[id]; f != nil {
				f()
			}
		})
	}))
	for _, f := range a.pendingFiles {
		a.importPath(f)
	}
	a.pendingFiles = nil
	ui.Row().Style(sFill).Children(func() {
		ui.Show(func() bool { return a.SidebarShown.Get() }, func() {
			a.sidebar(c)
			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(s.Palette.Border))
		})
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Background(cCanvas)).Children(func() {
			ui.TabPanels(ui.NewMemo(func() int { return int(a.Page.Get()) }),
				a.livePage, a.sightPage, a.scorePage, a.coursePage, a.intervalPage, a.metronomePage)
		})
	}).OnFileDrop(func(files []string) {
		for _, f := range files {
			a.importPath(f)
		}
	})
}

// applyTheme follows the appearance setting, the system's accent and its
// accessibility settings.
func (a *App) applyTheme(c *ui.Context) {
	light, dark := themes()
	ui.Effect(func() {
		p := c.Preferences()
		l, d := light.WithPreferences(p), dark.WithPreferences(p)
		switch a.Settings.Get().Appearance {
		case store.Light:
			c.SetTheme(l)
		case store.Dark:
			c.SetTheme(d)
		default:
			c.SetThemes(l, d)
		}
	})
}

// installKeys plays the computer's keyboard as a piano (GarageBand's
// musical typing, Z / X for octaves), sends Space to the page and the
// arrows to its measures and pieces.
func (a *App) installKeys(c *ui.Context) {
	root := c.Root()
	root.OnKey(func(ev ui.KeyEvent) bool {
		if a.pianoKey(c, ev, true) {
			return true
		}
		if ev.Mods&(ui.Cmd|ui.Ctrl|ui.Alt) != 0 || c.FocusTakesText() {
			return false
		}
		id := map[ui.Key]string{ui.KeyLeft: "prevmeasure", ui.KeyRight: "nextmeasure", ui.KeyUp: "prevpiece", ui.KeyDown: "nextpiece"}[ev.Key]
		if f := a.Actions[id]; f != nil {
			f()
			return true
		}
		return false
	})
	root.OnKeyUp(func(ev ui.KeyEvent) bool { return a.pianoKey(c, ev, false) })
}

// pianoKey handles a key of musical typing, and Space; false for others.
func (a *App) pianoKey(c *ui.Context, ev ui.KeyEvent, down bool) bool {
	k := ev.Physical
	if k == 0 {
		k = ev.Key
	}
	if !down {
		if m, ok := a.keysDown[k]; ok {
			delete(a.keysDown, k)
			a.ScreenKeyUp(m)
			return true
		}
		return false
	}
	if ev.Mods&(ui.Cmd|ui.Ctrl|ui.Alt) != 0 || c.FocusTakesText() {
		return false
	}
	switch k {
	case ui.KeySpace:
		if !ev.Repeat && a.OnSpace != nil {
			a.OnSpace()
		}
		return true
	case ui.KeyZ:
		a.octave = max(1, a.octave-1)
		a.toast(fmt.Sprintf("电脑键盘从 C%d 起", a.octave))
		return true
	case ui.KeyX:
		a.octave = min(7, a.octave+1)
		a.toast(fmt.Sprintf("电脑键盘从 C%d 起", a.octave))
		return true
	}
	off, ok := computerKeys[k]
	if !ok {
		return false
	}
	if _, held := a.keysDown[k]; held || ev.Repeat {
		return true
	}
	m := (a.octave+1)*12 + off
	a.keysDown[k] = m
	a.ScreenKeyDown(m)
	return true
}

// header is a page's toolbar in the title bar: its title, its controls,
// then the MIDI keyboard's status.
func (a *App) header(title func() string, controls func(roomy func() bool)) {
	c := ui.Current()
	bar := c.TitleBar()
	showDevices := ui.NewSignal(false)
	var row ui.Element
	// A narrow window keeps the MIDI status to its dot.
	roomy := func() bool { return row.Size().Get().Width >= 980 }
	row = ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		left := float32(20)
		if !a.SidebarShown.Get() {
			left = max(left, b.Left+12)
		}
		return s.Of(s.Width(s.Fill), s.Height(max(b.Height, 52)), s.PaddingLeft(left), s.PaddingRight(14), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	}))
	row.Children(func() {
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(cInk), s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(40))
		controls(roomy)
		midiBtn := ui.Button("").Label("MIDI 键盘").Tooltip("MIDI 键盘的连接状态与设备").OnClick(func() { showDevices.Set(!showDevices.Peek()) })
		midiBtn.Children(func() {
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { m, _, _ := a.midiStatus(); return m }).Style(s.FontSize(11), s.TextColor(func() s.Color { _, c, _ := a.midiStatus(); return c }))
				ui.Show(roomy, func() {
					ui.Text(func() string { _, _, t := a.midiStatus(); return t }).Style(s.FontSize(12), s.MaxWidth(150), s.MaxLines(1), s.Ellipsis("…"))
				})
			})
		})
		ui.Popover(midiBtn, showDevices, func(panel ui.Element) { a.devicesPanel(panel) }, ui.Placement{Side: ui.SideBottom, Offset: 6})
	})
}

func (a *App) midiStatus() (string, s.Color, string) {
	m := a.Midi.Get()
	switch m.Status {
	case MidiUnsupported:
		return "○", cTertiary, "屏幕琴键"
	case MidiConnected:
		if m.Connected != nil {
			return "●", cCorrect, m.Connected.Short
		}
	case MidiConnecting:
		return "◌", cMissed, "正在连接…"
	case MidiLost:
		return "✗", cWrong, "已断开"
	}
	return "○", cSecondary, "未连接 MIDI 键盘"
}

func (a *App) devicesPanel(panel ui.Element) {
	panel.Label("MIDI 设备").Style(s.Width(380), s.Gap(10), s.Padding(16))
	ui.Text("MIDI 设备").Style(sH2)
	ui.Show(func() bool { return a.Midi.Get().Status == MidiUnsupported }, func() {
		ui.Text("CoreMIDI 不可用，只能用屏幕琴键或电脑键盘。").Style(sMuted)
	})
	ui.Show(func() bool { return a.Midi.Get().Err != "" }, func() {
		ui.Text(func() string { return "✗ " + a.Midi.Get().Err }).Style(sBody, s.TextColor(cWrong))
	})
	ui.Dynamic(func() {
		m := a.Midi.Get()
		if len(m.Devices) == 0 {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("没有发现 MIDI 设备").Style(sBody)
				ui.Text("用 USB 线接上键盘后会自动连接；蓝牙 MIDI 键盘先在“音频 MIDI 设置”里配对。").Style(sSmall)
			})
		}
		for _, d := range m.Devices {
			kind := map[string]string{"usb": "USB", "bluetooth": "蓝牙", "virtual": "虚拟"}[d.Transport]
			sum := fmt.Sprintf("%s · 输出 %d · 输入 %d", kind, d.Outputs, d.Inputs)
			connected := m.Connected != nil && m.Connected.ID == d.ID
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(8, 10), s.Radius(8), s.Cursor(s.CursorPointer),
				s.Hover(s.Background(cChip))).Role(ui.RoleButton).Label(d.Name).
				OnClick(func() { a.Connect(d.ID) }).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text(d.Name).Style(sBody)
					ui.Text(sum).Style(sSmall)
				})
				if connected {
					ui.Text("● 已连接").Style(s.FontSize(12), s.TextColor(cCorrect))
				}
			})
		}
	})
	ui.Divider()
	ui.Text("没有 MIDI 键盘时：点屏幕琴键，或用电脑键盘 A S D F G H J K L（白键）、W E T Y U O P（黑键），Z / X 换八度。").Style(sSmall)
}

// Sidebar.

type navItem struct {
	id, label, badge, access string
	icon                     *ui.SVG
}

func (a *App) sidebar(c *ui.Context) {
	bar := c.TitleBar()
	sel := ui.NewSignal("")
	// The selection follows the page and the piece open.
	ui.Watch(func() string { return a.navID(a.Page.Get(), a.Piece.Get(), a.Book.Get()) }, func(id, _ string) { sel.Set(id) })
	ui.Watch(func() string { return sel.Get() }, func(id, prev string) {
		if id != "" && id != prev && id != a.navID(a.Page.Peek(), a.Piece.Peek(), a.Book.Peek()) {
			a.navigate(id)
		}
	})
	opens := map[string]*ui.Signal[bool]{}
	openOf := func(id string) *ui.Signal[bool] {
		if o, ok := opens[id]; ok {
			return o
		}
		o := ui.NewSignal(id == a.Book.Peek())
		opens[id] = o
		return o
	}
	builtInsOpen, importsOpen := ui.NewSignal(true), ui.NewSignal(true)
	ui.Column().Style(s.Width(sidebarWidth), s.Height(s.Fill), s.NoShrink(true), s.Background(cCard)).Children(func() {
		ui.Box().DragWindow().Style(s.Dynamic(func() s.Attr { return s.Of(s.Width(s.Fill), s.Height(max(bar.Get().Height, 52))) }))
		ui.Box().Style(s.Width(s.Fill), s.PaddingX(12), s.PaddingBottom(8)).Children(func() {
			ui.SearchField(a.Query).Placeholder("搜索曲目（⌘F）").Label("搜索曲目").Ref(&a.searchEl).Style(s.Width(s.Fill))
		})
		ui.Show(func() bool { return a.Query.Get() != "" && !a.searchHits() }, func() {
			ui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(10), s.Gap(2)).Children(func() {
				ui.Text("没有找到曲目").Style(sBody, s.TextColor(cSecondary))
				ui.Text(func() string { return "没有和“" + a.Query.Get() + "”匹配的曲目" }).Style(sSmall)
			})
		})
		ui.Sidebar(sel, func() {
			ui.SidebarSection("练习", nil, func() {
				for _, p := range []Page{PageLive, PageSight, PageInterval, PageMetronome} {
					ui.SidebarItem(pageIDs[p], pageIcons[p], p.Zh())
				}
			})
			ui.DynamicOn(func() string {
				a.Version.Get()
				var ids []string
				for _, b := range a.Books() {
					ids = append(ids, b.ID+"\x00"+b.Zh)
				}
				return strings.Join(ids, "\x01")
			}, func(string) {
				for _, b := range a.Books() {
					ui.SidebarSection(b.Zh, openOf(b.ID), func() {
						ui.Dynamic(func() {
							for _, it := range a.courseItems(b) {
								el := ui.SidebarItem(it.id, it.icon, it.label).Label(it.access)
								if it.badge != "" {
									el.Children(func() { ui.Text(it.badge).Style(s.FontSize(11), s.TextColor(cTertiary)) })
								}
							}
						})
					})
				}
			})
			ui.SidebarSection("内置曲目", builtInsOpen, func() {
				ui.Dynamic(func() {
					q := strings.ToLower(a.Query.Get())
					for _, bi := range a.BuiltIns {
						if q != "" && !strings.Contains(strings.ToLower(bi.Zh+bi.Title), q) {
							continue
						}
						ui.SidebarItem("b:"+bi.File, nil, bi.Zh)
					}
				})
			})
			ui.SidebarSectionWith("导入的乐谱", importsOpen, ui.SidebarSectionOptions{Action: &ui.SidebarAction{
				Icon: plusIcon, Label: "导入乐谱…（⌘O）", OnClick: func() { a.importScore() },
			}}, func() {
				ui.Dynamic(func() {
					a.Version.Get()
					q := strings.ToLower(a.Query.Get())
					for _, im := range a.Store.Imports() {
						if q != "" && !strings.Contains(strings.ToLower(im.Name), q) {
							continue
						}
						ui.SidebarItem("i:"+im.Key, nil, im.Name).ContextMenu(func(m *ui.Menu) {
							m.Item("打开").OnClick(func() { sel.Set("i:" + im.Key) })
							m.Separator()
							m.Item("删除").Danger().OnClick(func() {
								a.Store.DeleteImport(im.Key)
								a.Version.Update(func(v int) int { return v + 1 })
							})
						})
					}
				})
			})
		}).Label("导航").Style(s.Grow(1), s.Width(s.Fill)).
			// Musical typing wins over the sidebar's type-to-select; the
			// search field finds pieces.
			OnKey(func(ev ui.KeyEvent) bool { return a.pianoKey(c, ev, true) }).
			OnKeyUp(func(ev ui.KeyEvent) bool { return a.pianoKey(c, ev, false) })
	})
}

// searchHits says whether any piece matches the sidebar's search.
func (a *App) searchHits() bool {
	a.Version.Get()
	for _, b := range a.Books() {
		if len(a.courseItems(b)) > 0 {
			return true
		}
	}
	q := strings.ToLower(a.Query.Get())
	for _, bi := range a.BuiltIns {
		if strings.Contains(strings.ToLower(bi.Zh+bi.Title), q) {
			return true
		}
	}
	for _, im := range a.Store.Imports() {
		if strings.Contains(strings.ToLower(im.Name), q) {
			return true
		}
	}
	return false
}

var plusIcon = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>`)

var pageIDs = map[Page]string{PageLive: "live", PageSight: "sight", PageInterval: "interval", PageMetronome: "metronome"}

// navID is the sidebar item of what shows.
func (a *App) navID(p Page, piece *Piece, book string) string {
	switch p {
	case PageScore:
		if piece == nil {
			return ""
		}
		switch {
		case piece.Book != "":
			return fmt.Sprintf("e:%s:%d", piece.Book, piece.Index)
		case strings.HasPrefix(piece.Key, "builtin:"):
			return "b:" + strings.TrimPrefix(piece.Key, "builtin:")
		default:
			return "i:" + piece.Key
		}
	case PageCourse:
		return "course:" + book
	}
	return pageIDs[p]
}

func (a *App) navigate(id string) {
	kind, rest, _ := strings.Cut(id, ":")
	switch kind {
	case "course":
		a.Book.Set(rest)
		a.UpdateSettings(func(x *store.Settings) { x.Book = rest })
		a.Page.Set(PageCourse)
	case "e":
		book, idx, _ := strings.Cut(rest, ":")
		var i int
		fmt.Sscan(idx, &i)
		if a.OpenCourse(book, i) {
			a.Page.Set(PageScore)
		} else {
			a.toast("这首曲子打不开，先练下一首吧。")
		}
	case "b":
		for _, b := range a.BuiltIns {
			if b.File == rest {
				if p := a.BuiltInPiece(b); p != nil {
					a.SetPiece(p)
					a.Page.Set(PageScore)
				}
			}
		}
	case "i":
		for _, im := range a.Store.Imports() {
			if im.Key == rest {
				if p := a.ImportedPiece(im); p != nil {
					a.SetPiece(p)
					a.Page.Set(PageScore)
				} else {
					a.toast("这份乐谱已经不在了，请重新导入。")
				}
			}
		}
	default:
		for p, pid := range pageIDs {
			if pid == id {
				a.Page.Set(p)
			}
		}
	}
}

// courseItems are a book's sidebar rows: its overview, then every entry
// with its status, filtered by the search.
func (a *App) courseItems(b course.Book) []navItem {
	a.Version.Get()
	q := strings.ToLower(a.Query.Get())
	set := a.Settings.Get()
	entries := a.Course(b.ID)
	st := a.Store.Course(b.ID)
	var out []navItem
	if q == "" {
		passed := 0
		for i, e := range entries {
			if course.ProgressOf(i, a.Store.Piece(e.StoreKey()), st, set.Pass, e.TargetBpm()).Status == course.Passed {
				passed++
			}
		}
		out = append(out, navItem{"course:" + b.ID, "课程总览", fmt.Sprintf("%d/%d", passed, len(entries)), fmt.Sprintf("课程总览，已过关 %d / %d", passed, len(entries)), overviewIcon})
	}
	for i, e := range entries {
		label := e.Label
		if e.Title != "" && !strings.Contains(label, e.Title) {
			label += " " + e.Title
		}
		if q != "" && !strings.Contains(strings.ToLower(label+e.Focus), q) {
			continue
		}
		p := course.ProgressOf(i, a.Store.Piece(e.StoreKey()), st, set.Pass, e.TargetBpm())
		out = append(out, navItem{fmt.Sprintf("e:%s:%d", b.ID, i), label, "", label + "，" + p.Status.Zh(), statusIcons[p.Status]})
	}
	return out
}

func mustSVG(src string) *ui.SVG {
	svg, err := ui.ParseSVG([]byte(src))
	if err != nil {
		panic(err)
	}
	return svg
}
