package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/course"
	"github.com/nimrc/piano-practice-desktop/internal/engrave"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

// scoreMargin is the paper's inner margin around the engraving.
const scoreMargin = 24

func (a *App) scorePage() {
	m := newScoreModel(a)
	a.scoreModel = m
	ui.OnCleanup(a.Hub.Subscribe(m.on))
	ui.Watch(func() *Piece { return a.Piece.Get() }, func(p, _ *Piece) {
		if p == nil {
			if len(a.BuiltIns) > 0 {
				if bp := a.BuiltInPiece(a.BuiltIns[0]); bp != nil {
					a.SetPiece(bp)
				}
			}
			return
		}
		m.pieceChanged()
	})
	// 慢速 follows the 起始速度 setting.
	ui.Watch(func() int { return a.Settings.Get().StartBpm }, func(_, _ int) { m.bump() })
	showOptions := ui.NewSignal(false)
	showHistory := ui.NewSignal(false)
	actions := a.scoreActions(m, showOptions, showHistory)
	ui.Watch(func() Page { return a.Page.Get() }, func(p, _ Page) {
		if p != PageScore {
			if m.busy() {
				m.setActivity(idle)
			}
			return
		}
		a.Actions = actions
		a.OnSpace = actions["start"]
	})

	// What is open shows in Control Center's Now Playing, for the media keys.
	ui.Watch(func() string {
		m.v.Get()
		p := a.Piece.Get()
		if p == nil || a.Page.Get() != PageScore {
			return ""
		}
		return fmt.Sprintf("%s\x00%d", p.Name, m.act)
	}, func(key, _ string) {
		if key == "" {
			mygo.NowPlaying.Clear()
			return
		}
		name, _, _ := strings.Cut(key, "\x00")
		state, artist := mygo.PlaybackPaused, "钢琴练习"
		switch m.act {
		case demo:
			state, artist = mygo.PlaybackPlaying, "钢琴练习 · 示范"
		case running, replay:
			state = mygo.PlaybackPlaying
		}
		mygo.NowPlaying.Set(mygo.NowPlayingInfo{Title: name, Artist: artist, State: state, Rate: 1,
			Commands: mygo.MediaPlay | mygo.MediaPause | mygo.MediaNext | mygo.MediaPrevious})
	})
	ui.Column().Style(sFill).Children(func() {
		a.header(func() string {
			p := a.Piece.Get()
			if p == nil {
				return "跟弹"
			}
			if b, ok := a.BookOf(p.Book); ok {
				return b.Zh + " · " + p.Name
			}
			return p.Name
		}, func(roomy func() bool) { a.scoreToolbar(m, showOptions, actions, roomy) })
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingX(20), s.PaddingBottom(12), s.Gap(6)).Children(func() {
			a.scoreStatus(m)
			a.scoreSheet(m)
			a.keyboard(Keyboard{
				Height: 112,
				Range: func() (int, int) {
					m.v.Get()
					return m.keyRange()
				},
				Marks: func() map[int]s.Color {
					m.v.Get()
					out := map[int]s.Color{}
					if m.keyHint {
						for k := range m.expected() {
							out[k] = cAccentMark
						}
					}
					for k := range m.playing {
						out[k] = cCorrectMark
					}
					if m.wrongKey >= 0 {
						out[m.wrongKey] = cWrong
					}
					return out
				},
				Glyphs: func() map[int]string {
					m.v.Get()
					out := map[int]string{}
					if m.keyHint {
						for k := range m.expected() {
							out[k] = "•"
						}
					}
					if m.wrongKey >= 0 {
						out[m.wrongKey] = "✗"
					}
					return out
				},
			})
		})
	})
	ui.Dialog(showHistory, func(panel ui.Element) { a.historyPanel(panel, m, showHistory) })
}

// scoreActions are the page's menu commands.
func (a *App) scoreActions(m *scoreModel, showOptions, showHistory *ui.Signal[bool]) map[string]func() {
	idleOnly := func(f func()) func() {
		return func() {
			if !m.busy() && m.loaded != nil {
				f()
			}
		}
	}
	begin := func() {
		if m.mode == practice.Wait {
			m.restart(-1)
		} else {
			m.setActivity(running)
		}
	}
	main := func() {
		switch {
		case m.loaded == nil:
		case m.busy():
			m.setActivity(idle)
		default:
			begin()
		}
	}
	lastRecording := func() *course.Attempt {
		atts := m.record().Attempts
		for i := len(atts) - 1; i >= 0; i-- {
			if len(atts[i].Recording) > 0 {
				return &atts[i]
			}
		}
		return nil
	}
	step := func(d int) func() {
		return idleOnly(func() {
			if m.mode == practice.Wait {
				at, _ := m.measureNow()
				m.measureTap(at + d)
			} else if m.loopOn {
				m.pickMeasure(min(m.measures()-1, max(0, m.loopLo+d)))
			}
		})
	}
	piece := func(d int) func() {
		return idleOnly(func() {
			if p := a.Piece.Peek(); p != nil && p.Book != "" {
				a.OpenCourse(p.Book, p.Index+d)
			}
		})
	}
	return map[string]func(){
		"start": main,
		// The toolbar's primary button: during a demo it still means start,
		// so it ends the demo and begins the pass.
		"begin": func() {
			switch {
			case m.loaded == nil:
			case m.act == demo:
				m.setActivity(idle)
				begin()
			default:
				main()
			}
		},
		"demo": func() {
			if m.act == demo {
				m.setActivity(idle)
			} else if m.loaded != nil {
				m.setActivity(demo)
			}
		},
		"replay": idleOnly(func() {
			if at := lastRecording(); at != nil {
				m.setActivity(replay, at.Recording...)
			}
		}),
		"tempo": idleOnly(func() {
			sc := m.scale()
			if m.bpm() == sc.Target {
				m.setBpm(sc.Slow)
			} else {
				m.setBpm(sc.Target)
			}
		}),
		"faster": idleOnly(func() {
			if u, ok := m.scale().Up(m.bpm()); ok {
				m.setBpm(u)
			}
		}),
		"slower": idleOnly(func() {
			if d, ok := m.scale().Down(m.bpm()); ok {
				m.setBpm(d)
			}
		}),
		"wait":        idleOnly(func() { m.setMode(practice.Wait) }),
		"elastic":     idleOnly(func() { m.setMode(practice.Elastic) }),
		"tempomode":   idleOnly(func() { m.setMode(practice.Tempo) }),
		"left":        idleOnly(func() { m.setHands(score.LeftHand) }),
		"both":        idleOnly(func() { m.setHands(score.BothHands) }),
		"right":       idleOnly(func() { m.setHands(score.RightHand) }),
		"prevmeasure": step(-1),
		"nextmeasure": step(1),
		"skip": func() {
			if m.mode == practice.Wait && !m.busy() {
				m.skip()
			}
		},
		"loop":      idleOnly(func() { m.setLoopOn(!m.loopOn) }),
		"hard":      idleOnly(m.hardSpot),
		"prevpiece": piece(-1),
		"nextpiece": piece(1),
		"history":   func() { showHistory.Set(true) },
		"options":   func() { showOptions.Set(!showOptions.Peek()) },
		"export": func() {
			if at := lastRecording(); at != nil {
				name := "practice"
				if p := a.Piece.Peek(); p != nil {
					name = p.Name
				}
				a.exportMidi(fmt.Sprintf("%s-%d.mid", name, at.At), at.Recording)
			} else {
				a.toast("这首还没有录下的一遍")
			}
		},
	}
}

// keyRange is the keyboard's span: the score's notes, at least C3–C6.
func (m *scoreModel) keyRange() (int, int) {
	lo, hi := 128, -1
	if m.loaded != nil {
		for _, st := range m.loaded.Score.Steps {
			for _, n := range st.Notes {
				if n.Hand != score.Teacher {
					lo, hi = min(lo, n.Midi), max(hi, n.Midi)
				}
			}
		}
	}
	if hi < 0 {
		return 36, 84
	}
	return min(48, lo/12*12), max(84, (hi/12+1)*12)
}

func (a *App) scoreToolbar(m *scoreModel, showOptions *ui.Signal[bool], actions map[string]func(), roomy func() bool) {
	busy := func() bool { m.v.Get(); return m.busy() }
	// In a narrow window ⌘↑ / ⌘↓ (and the 练习 menu) still change pieces.
	ui.Show(func() bool { p := a.Piece.Get(); return p != nil && p.Book != "" && roomy() }, func() {
		ui.Button("‹").Label("上一首").Tooltip("上一首（⌘↑）").Style(s.Width(30)).
			Disabled(func() bool { p := a.Piece.Get(); return busy() || p == nil || p.Index <= 0 }).OnClick(actions["prevpiece"])
		ui.Button("›").Label("下一首").Tooltip("下一首（⌘↓）").Style(s.Width(30)).Disabled(func() bool {
			p := a.Piece.Get()
			return busy() || p == nil || p.Index+1 >= len(a.Course(p.Book))
		}).OnClick(actions["nextpiece"])
	})
	ui.Spacer()
	a.speedControl(m)
	ui.Box().Style(s.Width(6))
	ui.Button("").Label("示范").Tooltip("示范：App 按当前速度弹一遍（⌘D）").Disabled(func() bool { m.v.Get(); return m.loaded == nil || (m.busy() && m.act != demo) }).
		OnClick(actions["demo"]).Children(func() {
		ui.Icon(func() *ui.SVG {
			m.v.Get()
			if m.act == demo {
				return stopIcon
			}
			return playIcon
		}).Style(s.Width(12), s.Height(12))
		ui.Text(func() string {
			m.v.Get()
			if m.act == demo {
				return "停止示范"
			}
			return "示范"
		}).Style(s.NoWrap(true))
	})
	ui.PrimaryButton("").Style(s.MinWidth(84)).Tooltip("开始 / 停止（空格）").Disabled(func() bool { m.v.Get(); return m.loaded == nil }).
		OnClick(actions["begin"]).Children(func() {
		ui.Text(func() string {
			m.v.Get()
			switch m.act {
			case replay:
				return "停止回放"
			case running:
				return "停止"
			}
			if m.mode == practice.Wait {
				return "从头开始"
			}
			return "开始"
		}).Style(s.FontWeight(s.Semibold))
	})
	opt := ui.Button("练习选项").Tooltip("跟弹方式、循环、提示、伴奏音量、记录（⌥⌘O）").OnClick(actions["options"])
	ui.Popover(opt, showOptions, func(panel ui.Element) { a.optionsPanel(panel, m, showOptions) }, ui.Placement{Side: ui.SideBottom, Offset: 6})
	ui.Box().Style(s.Width(6))
}

// speedControl is − ♩=60 +, stepping along the tempo scale; clicking the
// readout toggles 慢速 / 原速.
func (a *App) speedControl(m *scoreModel) {
	ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Button("−").Label("减速").Style(s.Width(36)).
			Disabled(func() bool { m.v.Get(); _, ok := m.scale().Down(m.bpm()); return m.busy() || !ok }).
			OnClick(func() {
				if d, ok := m.scale().Down(m.bpm()); ok {
					m.setBpm(d)
				}
			})
		ui.Button("").Label("速度").Style(s.MinWidth(108)).Disabled(func() bool { m.v.Get(); return m.busy() }).
			OnClick(func() {
				sc := m.scale()
				if m.bpm() == sc.Target {
					m.setBpm(sc.Slow)
				} else {
					m.setBpm(sc.Target)
				}
			}).Children(func() {
			ui.Column().Style(s.Align(s.Center), s.Gap(0)).Children(func() {
				atTarget := func() bool { m.v.Get(); return m.bpm() == m.scale().Target }
				ui.Text(func() string { m.v.Get(); return fmt.Sprintf("%s = %d", m.beatGlyph(), m.bpm()) }).
					Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
						if atTarget() {
							return cAccent
						}
						return cInk
					}))
				ui.Text(func() string {
					m.v.Get()
					sc := m.scale()
					switch {
					case m.bpm() == sc.Target:
						return "100% · 原速"
					case m.bpm() == sc.Slow:
						return fmt.Sprintf("慢速 · 原速 %d", sc.Target)
					}
					return fmt.Sprintf("%d%% · 原速 %d", sc.Percent(m.bpm()), sc.Target)
				}).Style(s.FontSize(10), s.TextColor(func() s.Color {
					if atTarget() {
						return cAccent
					}
					return cSecondary
				}))
			})
		})
		ui.Button("+").Label("加速").Style(s.Width(36)).
			Disabled(func() bool { m.v.Get(); _, ok := m.scale().Up(m.bpm()); return m.busy() || !ok }).
			OnClick(func() {
				if u, ok := m.scale().Up(m.bpm()); ok {
					m.setBpm(u)
				}
			})
	})
}

type statusKey struct {
	act            activity
	mode           practice.FollowMode
	oneHand        bool
	hands          score.HandSelection
	countIn        int
	loopOn         bool
	lo, hi         int
	nextCourse     bool
	measures       int
	result         *practice.PassResult
	attempts       int
	loaded         bool
	pieceIsLeft    bool
	runningFigures bool
}

func (a *App) scoreStatus(m *scoreModel) {
	ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Gap(14), s.Align(s.Center), s.PaddingX(4)).Children(func() {
		key := func() statusKey {
			m.v.Get()
			a.Version.Get()
			p := a.Piece.Get()
			k := statusKey{act: m.act, mode: m.mode, oneHand: m.oneHand(), hands: m.hands(), countIn: m.countIn, loopOn: m.loopOn,
				lo: m.loopLo, hi: m.loopHi, measures: m.measures(), result: m.lastResult, loaded: m.loaded != nil}
			k.pieceIsLeft = p != nil && p.Hand != nil && *p.Hand == score.Left
			k.nextCourse = p != nil && p.Book != "" && m.passedNow && p.Index+1 < len(a.Course(p.Book))
			k.attempts = len(m.record().Attempts)
			k.runningFigures = m.act == running && m.mode != practice.Wait
			return k
		}
		ui.DynamicOn(key, func(k statusKey) {
			if k.oneHand {
				t := "右手曲"
				if k.pieceIsLeft {
					t = "左手曲"
				}
				ui.Text(t).Style(s.FontSize(15), s.TextColor(cSecondary))
			} else {
				order := []score.HandSelection{score.LeftHand, score.BothHands, score.RightHand}
				idx := 1
				for i, h := range order {
					if h == k.hands {
						idx = i
					}
				}
				choice([]string{"左手", "双手", "右手"}, func() int { return idx }, func(i int) { m.setHands(order[i]) }).
					Label("练哪只手").Disabled(k.act != idle)
			}
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				if k.countIn > 0 {
					ui.Text(fmt.Sprintf("预备 %d", k.countIn)).Style(s.FontSize(36), s.FontWeight(s.Bold), s.TextColor(cAccent))
					return
				}
				ui.Text(func() string {
					m.v.Get()
					t := m.status
					if m.err != "" {
						t = m.err
					} else if m.loaded == nil {
						t = "正在加载乐谱…"
					}
					t, _, _ = strings.Cut(t, "\n")
					return t
				}).Style(s.FontSize(20), s.FontWeight(s.Medium), s.MaxLines(2), s.TextColor(func() s.Color {
					m.v.Get()
					switch {
					case m.err != "" || m.wrongKey >= 0:
						return cWrong
					case strings.HasPrefix(m.status, "长音松早了"):
						return cMissed
					case strings.HasPrefix(m.status, "这一遍") || strings.Contains(m.status, " 准"):
						return cCorrect
					}
					return cInk
				}))
			})
			if (k.mode == practice.Wait || k.act != idle) && k.measures > 1 {
				ui.Text(func() string {
					m.v.Get()
					if at, ok := m.measureNow(); ok {
						return fmt.Sprintf("第 %d / %d 小节", at+1, m.measures())
					}
					return ""
				}).Style(s.FontSize(15), s.TextColor(cSecondary), s.NoShrink(true))
			}
			if k.loopOn && k.measures > 1 {
				ui.Button(fmt.Sprintf("循环 %d–%d ×", k.lo+1, k.hi+1)).Disabled(k.act != idle).OnClick(func() { m.setLoopOn(false) })
			}
			if k.nextCourse && k.act == idle {
				ui.PrimaryButton("下一首 →").OnClick(func() { p := a.Piece.Peek(); a.OpenCourse(p.Book, p.Index+1) })
			}
			if k.runningFigures {
				fig := func(label string, value func() int, c s.Color) {
					ui.Column().Style(s.Align(s.Center), s.Gap(0)).Children(func() {
						ui.Text(func() string { m.v.Get(); return fmt.Sprint(value()) }).Style(s.FontSize(24), s.FontWeight(s.Bold), s.TextColor(c))
						ui.Text(label).Style(sSmall)
					})
				}
				if k.mode == practice.Tempo {
					fig("✓ 命中", func() int { return m.tempo.Hits }, cCorrect)
					fig("○ 漏弹", func() int { return m.tempo.Misses }, cMissed)
					fig("✗ 错音", func() int { return m.tempo.Wrongs }, cWrong)
				} else {
					fig("✓ 命中", func() int { return m.elastic.Hits }, cCorrect)
					fig("⏸ 停顿", func() int { return m.elastic.Hesitations }, cMissed)
					fig("✗ 错音", func() int { return m.elastic.Wrongs }, cWrong)
				}
				return
			}
			r := k.result
			if r == nil {
				if at := m.record().Attempts; len(at) > 0 {
					r = &at[len(at)-1].Result
				}
			}
			if r != nil && k.loaded {
				figure := func(label string, v int, c s.Color) {
					ui.Column().Style(s.Align(s.Center), s.Gap(0)).Children(func() {
						ui.Text(fmt.Sprint(v)).Style(s.FontSize(24), s.FontWeight(s.Bold), s.TextColor(c))
						ui.Text(label).Style(sSmall)
					})
				}
				figure("音准", r.Pitch, cInk)
				if r.Rhythm != nil {
					figure("节奏", *r.Rhythm, cInk)
				}
				figure("总分", r.Overall(), cAccent)
				heatmap(r.MeasureErrors[:min(len(r.MeasureErrors), k.measures)], m.region(), 300, func(i int) { m.pickMeasure(i) })
			}
		})
	})
}

// heatmap is errors per measure; clicking a cell loops that measure.
func heatmap(errors []int, loop *score.Measures, maxW float32, pick func(int)) {
	ramp := []float32{0, 0.3, 0.6, 0.95}
	ui.Row().Style(s.Gap(2), s.MaxWidth(maxW), s.Overflow(s.ScrollX), s.NoShrink(true)).Children(func() {
		for i, e := range errors {
			lv := practice.HeatLevel(e)
			ink := cInk
			if lv >= 2 {
				ink = s.Hex("#FFFFFF")
			}
			bg := cChip.Mix(cWrong, ramp[lv])
			cell := ui.Column().Style(s.Width(28), s.Height(40), s.Align(s.Center), s.Justify(s.Center), s.Radius(6), s.Background(bg), s.NoShrink(true), s.Cursor(s.CursorPointer)).
				Label(fmt.Sprintf("第 %d 小节，%d 处错", i+1, e))
			if loop != nil && loop.Contains(i) {
				cell.Style(s.BorderWidth(2), s.BorderColor(cAccent))
			}
			if pick != nil {
				cell.OnClick(func() { pick(i) })
			}
			cell.Children(func() {
				ui.Text(fmt.Sprint(i+1)).Style(s.FontSize(10), s.TextColor(ink))
				t := "·"
				if e > 0 {
					t = fmt.Sprint(e)
				}
				ui.Text(t).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(ink))
			})
		}
	})
}

// engraveKey is what the engraving depends on.
type engraveKey struct {
	loaded      *score.Loaded
	width       float32
	zoom        int
	showTeacher bool
}

func (a *App) scoreSheet(m *scoreModel) {
	c := ui.Current()
	loadedSig := ui.NewSignal[*score.Loaded](nil)
	ui.Effect(func() { m.v.Get(); loadedSig.Set(m.loaded) })
	width := ui.NewSignal[float32](0)
	var engr *engrave.Engraving
	var engrKey engraveKey
	engraving := func() *engrave.Engraving {
		set := a.Settings.Peek()
		k := engraveKey{loadedSig.Peek(), width.Peek(), set.ScoreZoom, set.ShowTeacher}
		if k.loaded == nil || k.width < 200 {
			return nil
		}
		if k != engrKey {
			engrKey = k
			space := float32(7.5) * float32(k.zoom) / 100
			engr = engrave.Layout(k.loaded.Sheet, engrave.Options{Width: k.width - 2*scoreMargin, Space: space, ShowTeacher: k.showTeacher, Title: true})
		}
		return engr
	}
	var content ui.Element
	var pressCancel func()
	longFired := false
	menuMeasure := -1
	lastCursor := -2
	holder := ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	var sv ui.Element
	holder.Children(func() {
		sv = ui.ScrollView().Style(sFill, s.Background(cPaper), s.Radius(16))
		sv.Children(func() {
			content = ui.Box().Style(s.Width(s.Fill), s.Height(func() float32 {
				loadedSig.Get()
				width.Get()
				a.Settings.Get()
				if e := engraving(); e != nil {
					return e.Height + 2*scoreMargin
				}
				return 200
			})).
				Draw(func(p *ui.Painter, r ui.Rect) {
					e := engraving()
					if e == nil {
						return
					}
					ox, oy := r.X+scoreMargin, r.Y+scoreMargin
					if rg := m.region(); rg != nil {
						for _, b := range e.MeasureRects(rg.Lo, rg.Hi) {
							p.Fill(ui.Rect{X: ox + b.X, Y: oy + b.Y, W: b.W, H: b.H}, cLoop, 6)
						}
					}
					if ms, tick, ok := m.stepPlace(m.cursor); ok {
						if cr, ok := e.Cursor(ms, tick); ok {
							p.Fill(ui.Rect{X: ox + cr.X, Y: oy + cr.Y, W: cr.W, H: cr.H}, cCursor, 4)
						}
					}
					colors := m.noteColors()
					e.Draw(p, ox, oy, p.Visible(), engrave.Paint{Ink: cMusic, NoteColor: func(k engrave.NoteKey) (s.Color, bool) {
						c, ok := colors[k]
						return c, ok
					}})
					// Tags over their steps, raised where they would overlap.
					var placed []ui.Rect
					for _, t := range m.tags {
						ms, tick, ok := m.stepPlace(t.step)
						if !ok {
							continue
						}
						cr, ok := e.Cursor(ms, tick)
						if !ok {
							continue
						}
						col := cWrong
						if t.kind == "missed" {
							col = cMissed
						}
						l := p.ShapeText(t.text, s.Of(s.FontSize(11), s.FontWeight(s.Semibold)), 0)
						box := ui.Rect{X: ox + cr.X - 4, Y: oy + cr.Y - l.Height - 10, W: l.Width + 8, H: l.Height + 4}
						for moved := true; moved; {
							moved = false
							for _, q := range placed {
								if box.X < q.X+q.W && q.X < box.X+box.W && box.Y < q.Y+q.H && q.Y < box.Y+box.H {
									box.Y = q.Y - box.H - 2
									moved = true
								}
							}
						}
						placed = append(placed, box)
						p.Fill(box, cTagBg, 5)
						p.Text(l, box.X+4, box.Y+2, col)
					}
				}).
				OnPointer(func(ev ui.PointerEvent) {
					e := engraving()
					if e == nil {
						return
					}
					meas, ok := e.MeasureAt(ev.X-scoreMargin, ev.Y-scoreMargin)
					switch ev.Kind {
					case ui.PointerPress:
						if !ok {
							return
						}
						if ev.Button == 1 {
							menuMeasure = meas
							return
						}
						if ev.Mods&ui.Shift != 0 {
							m.measureLongPress(meas)
							return
						}
						longFired = false
						pressCancel = c.After(500*time.Millisecond, func() {
							longFired = true
							m.measureLongPress(meas)
						})
					case ui.PointerRelease:
						if pressCancel == nil {
							return
						}
						pressCancel()
						pressCancel = nil
						if !longFired && ok && ev.Button == 0 {
							m.measureTap(meas)
						}
					case ui.PointerCancel:
						if pressCancel != nil {
							pressCancel()
							pressCancel = nil
						}
					}
				})
		})
		a.handsWindow(m, holder.Size())
	})
	content.ContextMenu(func(menu *ui.Menu) {
		x := menuMeasure
		if x < 0 || m.loaded == nil || m.busy() {
			menu.Item("练习中不能改段落").Disabled(true)
			return
		}
		n := x + 1
		if m.mode == practice.Wait {
			menu.Item(fmt.Sprintf("从第 %d 小节开始", n)).OnClick(func() { m.measureTap(x) })
		}
		menu.Item(fmt.Sprintf("循环第 %d 小节", n)).OnClick(func() { m.pickMeasure(x) })
		if m.loopOn && (x < m.loopLo || x > m.loopHi) {
			menu.Item(fmt.Sprintf("把循环扩展到第 %d 小节", n)).OnClick(func() { m.measureLongPress(x) })
		}
		if m.loopOn {
			menu.Separator()
			menu.Item("取消循环").Shortcut(ui.Cmd, ui.KeyL).OnClick(func() { m.setLoopOn(false) })
		}
	})
	ui.Effect(func() {
		width.Set(sv.Size().Get().Width)
	})
	ui.Effect(func() {
		m.v.Get()
		a.Settings.Get()
		loadedSig.Get()
		width.Get()
		c.Post(content.Repaint)
		// Keep the cursor in view as it moves.
		if m.cursor == lastCursor {
			return
		}
		lastCursor = m.cursor
		e := engraving()
		if e == nil {
			return
		}
		if ms, tick, ok := m.stepPlace(m.cursor); ok {
			if cr, ok := e.Cursor(ms, tick); ok {
				c.Post(func() {
					content.Reveal(ui.Rect{X: 0, Y: cr.Y - 40, W: 10, H: cr.H + 2*scoreMargin + 80})
				})
			}
		}
	})
}

// importScore asks for MusicXML files and opens the last.
func (a *App) importScore() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "打开乐谱", Multiple: true,
			Filters: []mygo.FileFilter{{Name: "MusicXML", Extensions: []string{"musicxml", "xml", "mxl"}}}})
		if err != nil {
			return
		}
		for _, p := range paths {
			a.importPath(p)
		}
	}()
}

// importPath imports a MusicXML or .mxl file and opens it; safe from any
// goroutine.
func (a *App) importPath(path string) {
	go func() {
		data, err := os.ReadFile(path)
		var xml string
		if err == nil {
			xml, err = score.Decode(data)
		}
		var l *score.Loaded
		if err == nil {
			l, err = score.Load(xml)
		}
		a.do(func() {
			if err != nil {
				a.toast("这个文件打不开。请选 MusicXML 乐谱（.musicxml、.xml 或 .mxl）。")
				return
			}
			name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			if l.Title != "" {
				name = l.Title
			}
			im := a.Store.ImportScore(name, xml, int(l.QuarterBpm+0.5))
			a.Version.Update(func(v int) int { return v + 1 })
			if p := a.ImportedPiece(im); p != nil {
				a.SetPiece(p)
				a.Page.Set(PageScore)
			}
		})
	}()
}

func (a *App) optionsPanel(panel ui.Element, m *scoreModel, open *ui.Signal[bool]) {
	panel.Label("练习选项").Style(s.Width(420), s.MaxHeight(620), s.Padding(0))
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(14, 18), s.Gap(2)).Children(func() {
		ui.Dynamic(func() {
			m.v.Get()
			set := a.Settings.Get()
			busy := m.busy()
			ui.Text("模式").Style(sSection, s.PaddingTop(12))
			sum := map[practice.FollowMode]string{
				practice.Wait:    "等你弹对再往下走",
				practice.Elastic: "按速度走，犹豫时停住等你，不判漏弹",
				practice.Tempo:   "跟着节拍器按速度弹，打音准和节奏分",
			}[m.mode]
			settingRow("跟弹方式", sum, func() {
				choice([]string{"等待", "弹性", "按速度"}, func() int { return int(m.mode) }, func(i int) { m.setMode(practice.FollowMode(i)) }).Disabled(busy)
			})
			if m.mode == practice.Tempo {
				settingRow("渐进提速", fmt.Sprintf("过 %d 分后升一档，到原速为止", set.LadderScore), func() {
					toggle("渐进提速", func() bool { return a.Settings.Get().AutoSpeedUp }, func(v bool) {
						a.UpdateSettings(func(x *storeSettings) { x.AutoSpeedUp = v })
					})
				})
			}
			if m.mode == practice.Wait {
				settingRow("跳过当前音", "卡住时往下走一步，记作漏弹", func() {
					ui.Button("跳过").Disabled(busy).OnClick(func() { m.skip(); open.Set(false) })
				})
			}
			ui.Text("段落").Style(sSection, s.PaddingTop(12))
			loopSum := ""
			if m.loopOn && m.measures() > 1 {
				loopSum = fmt.Sprintf("第 %d – %d 小节", m.loopLo+1, m.loopHi+1)
			}
			settingRow("循环小节", loopSum, func() {
				toggle("循环小节", func() bool { m.v.Get(); return m.loopOn }, func(v bool) { m.setLoopOn(v) }).Disabled(m.measures() <= 1 || busy)
			})
			if m.loopOn && m.measures() > 1 {
				lo, hi := ui.NewSignal(float64(m.loopLo)), ui.NewSignal(float64(m.loopHi))
				ui.Text("拖动选择要循环的小节").Style(sSmall)
				ui.RangeSlider(lo, hi, 0, float64(m.measures()-1), 1).Style(s.Width(s.Fill)).Disabled(busy).
					OnChange(func() { m.setLoop(int(lo.Peek()+0.5), int(hi.Peek()+0.5)) })
			}
			settingRow("练难点", "把最近几遍错得最多的小节设成循环", func() {
				ui.Button("练难点").Disabled(busy || len(m.record().Attempts) == 0).OnClick(func() { m.hardSpot(); open.Set(false) })
			})
			ui.Text("提示").Style(sSection, s.PaddingTop(12))
			settingRow("琴键提示", "在屏幕琴键上标出下一个音", func() {
				toggle("琴键提示", func() bool { m.v.Get(); return m.keyHint }, func(v bool) { m.keyHint = v; m.bump() })
			})
			if handsBuilt && set.ShowHands && m.mode == practice.Wait {
				settingRow("看当前手型", "等待模式下显示当前音的机器手位置", func() {
					toggle("看当前手型", func() bool { m.v.Get(); return m.previewHands }, func(v bool) {
						m.previewHands = v
						m.previewRobot()
						m.bump()
					})
				})
			}
			if m.loaded != nil && m.loaded.Score.HasTeacher() {
				settingRow("显示老师声部", "", func() {
					toggle("显示老师声部", func() bool { return a.Settings.Get().ShowTeacher }, func(v bool) {
						a.UpdateSettings(func(x *storeSettings) { x.ShowTeacher = v })
					})
				})
			}
			ui.Text("伴奏音量").Style(sSection, s.PaddingTop(12))
			a.volumeRow("另一只手（单手练习时 App 弹）", func(x *storeSettings) (*int, *bool) { return &x.OtherVolume, &x.OtherMuted })
			teacher := "老师伴奏声部"
			if m.loaded == nil || !m.loaded.Score.HasTeacher() {
				teacher += "（这首没有）"
			}
			a.volumeRow(teacher, func(x *storeSettings) (*int, *bool) { return &x.TeacherVolume, &x.TeacherMuted })
			ui.Text("记录").Style(sSection, s.PaddingTop(12))
			atts := m.record().Attempts
			var last *course.Attempt
			for i := len(atts) - 1; i >= 0; i-- {
				if len(atts[i].Recording) > 0 {
					last = &atts[i]
					break
				}
			}
			settingRow("回放上一遍", "", func() {
				ui.Button("回放").Disabled(last == nil || busy).OnClick(func() {
					open.Set(false)
					m.setActivity(replay, last.Recording...)
				})
			})
			settingRow("练习记录", fmt.Sprintf("%d 遍", len(atts)), func() {
				ui.Button("查看…").Tooltip("⌘Y").OnClick(func() { open.Set(false); a.Actions["history"]() })
			})
		})
	})
}

func (a *App) volumeRow(title string, field func(x *storeSettings) (*int, *bool)) {
	get := func() (int, bool) {
		x := a.Settings.Get()
		v, muted := field(&x)
		return *v, *muted
	}
	ui.Column().Style(s.Gap(4), s.PaddingY(4)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(sBody, s.Grow(1))
			ui.Text(func() string {
				v, muted := get()
				if muted {
					return "静音"
				}
				return fmt.Sprint(v)
			}).Style(sMuted)
			toggle(title, func() bool { _, muted := get(); return !muted }, func(on bool) {
				a.UpdateSettings(func(x *storeSettings) { _, muted := field(x); *muted = !on })
			})
		})
		v0, _ := get()
		vol := ui.NewSignal(float64(v0))
		ui.Slider(vol, 0, 100).Style(s.Width(s.Fill)).Disabled(func() bool { _, muted := get(); return muted }).
			OnChange(func() {
				a.UpdateSettings(func(x *storeSettings) { v, _ := field(x); *v = int(vol.Peek() + 0.5) })
			})
	})
}

func (a *App) historyPanel(panel ui.Element, m *scoreModel, open *ui.Signal[bool]) {
	panel.Label("练习记录").Style(s.Width(680), s.MaxHeight(720), s.Padding(0))
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(20), s.Gap(10)).Children(func() {
		ui.Dynamic(func() {
			a.Version.Get()
			atts := m.record().Attempts
			ui.Text(fmt.Sprintf("练习记录（%d 遍）", len(atts))).Style(sTitle)
			if len(atts) == 0 {
				ui.Text("还没有记录。弹完一遍后会自动保存。").Style(sMuted)
			}
			name := "practice"
			if p := a.Piece.Peek(); p != nil {
				name = p.Name
			}
			for i := len(atts) - 1; i >= 0 && i >= len(atts)-60; i-- {
				at := atts[i]
				ui.Column().Style(sCard, s.Background(cChip), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
							mode := "等待模式"
							if at.TempoMode {
								mode = fmt.Sprintf("按速度 %d%%", at.Percent)
							} else if at.Result.Rhythm != nil {
								mode = fmt.Sprintf("弹性 %d%%", at.Percent)
							}
							line := time.UnixMilli(at.At).Format("1月2日 15:04") + " · " + mode + " · " + at.Hands.Zh()
							if at.Loop != nil {
								line += fmt.Sprintf(" · 第 %d–%d 小节", at.Loop.Lo+1, at.Loop.Hi+1)
							}
							ui.Text(line).Style(sSmall)
							ui.Text(resultLine(at.Result)).Style(sBody, s.FontWeight(s.Semibold), s.TextColor(cInk))
						})
						if len(at.Recording) > 0 {
							ui.Button("回放").OnClick(func() {
								open.Set(false)
								m.setActivity(replay, at.Recording...)
							})
							ui.Button("导出 MIDI").OnClick(func() { a.exportMidi(fmt.Sprintf("%s-%d.mid", name, at.At), at.Recording) })
						}
					})
					heatmap(at.Result.MeasureErrors[:min(len(at.Result.MeasureErrors), m.measures())], at.Loop, 620, nil)
				})
			}
		})
		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.PrimaryButton("完成").OnClick(func() { open.Set(false) })
		})
	})
}

// exportMidi saves a recorded pass as a Standard MIDI File.
func (a *App) exportMidi(name string, events []practice.RecEvent) {
	c := a.c
	data := practice.WriteSMF(events)
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "导出 MIDI", DefaultPath: name,
			Filters: []mygo.FileFilter{{Name: "MIDI", Extensions: []string{"mid"}}}})
		if err != nil || path == "" {
			return
		}
		err = os.WriteFile(path, data, 0o644)
		c.Post(func() {
			if err != nil {
				a.toast("没能导出，请再试一次。")
			} else {
				a.toast("已导出 MIDI 文件")
			}
		})
	}()
}

// ImportFile imports a file opened with the app, once the window is up.
func (a *App) ImportFile(path string) {
	if a.c == nil {
		a.pendingFiles = append(a.pendingFiles, path)
		return
	}
	a.importPath(path)
}
