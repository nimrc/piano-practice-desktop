package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/input"
	"github.com/nimrc/piano-practice-desktop/internal/music"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
)

type intervalPrefs struct {
	Mode       practice.QuizMode
	Enabled    []music.Interval
	Directions []music.Direction
	Harmonic   bool
}

// intervalPage is 音程: play, name or hear intervals.
func (a *App) intervalPage() {
	var pr intervalPrefs
	if !a.Store.Prefs("interval", &pr) {
		pr = intervalPrefs{Mode: practice.PlaySecond}
	}
	if len(pr.Enabled) == 0 {
		pr.Enabled = append([]music.Interval(nil), music.Intervals...)
	}
	if len(pr.Directions) == 0 {
		pr.Directions = []music.Direction{music.Up}
	}
	prefs := ui.NewSignalFunc(pr, func(x, y intervalPrefs) bool { return false })
	v := ui.NewSignal(0)
	bump := func() { v.Update(func(x int) int { return x + 1 }) }
	var quiz *practice.IntervalQuiz
	var fb feedback
	wrongKey := -1
	var solved *practice.Question
	playQuestion := func() {
		q := quiz.Question
		if prefs.Peek().Harmonic {
			a.Reference([]int{q.Root.Midi(), q.Second.Midi()}, 1400, 0)
		} else {
			a.Reference([]int{q.Root.Midi(), q.Second.Midi()}, 800, 750)
		}
	}
	rebuild := func() {
		p := prefs.Peek()
		cfg := practice.DefaultQuizConfig()
		cfg.Mode, cfg.Harmonic = p.Mode, p.Harmonic
		cfg.Intervals, cfg.Directions = map[music.Interval]bool{}, map[music.Direction]bool{}
		for _, i := range p.Enabled {
			cfg.Intervals[i] = true
		}
		for _, d := range p.Directions {
			cfg.Directions[d] = true
		}
		quiz = practice.NewIntervalQuiz(cfg, newRand())
		fb, wrongKey, solved = feedback{}, -1, nil
		bump()
		if p.Mode == practice.Ear && a.Page.Peek() == PageInterval {
			playQuestion()
		}
	}
	update := func(f func(*intervalPrefs)) {
		p := prefs.Peek()
		f(&p)
		prefs.Set(p)
		a.Store.SavePrefs("interval", p)
		rebuild()
	}
	rebuild()
	next := func() {
		quiz.NextQuestion()
		solved, wrongKey, fb = nil, -1, feedback{}
		bump()
		if prefs.Peek().Mode == practice.Ear {
			playQuestion()
		}
	}
	onResult := func(r practice.QuizResult) {
		set := a.Settings.Peek()
		switch r.Kind {
		case practice.QuizCorrect:
			q := r.Question
			solved, wrongKey = &q, -1
			fb = feedback{fmt.Sprintf("正确！%s → %s 是%s", q.Root.Label(set.Naming, true), q.Second.Label(set.Naming, true), q.Interval.Zh()), 1}
			if prefs.Peek().Mode == practice.Ear {
				playQuestion()
			}
		case practice.QuizWrong:
			wrongKey = -1
			switch {
			case r.Played > 0:
				wrongKey = r.Played
				fb = feedback{"错音：" + music.MidiLabel(r.Played, set.Naming, set.PreferFlat), 2}
			case r.Chosen > 0:
				again := "再看一次"
				if prefs.Peek().Mode == practice.Ear {
					again = "再听一次"
				}
				fb = feedback{"不是" + r.Chosen.Zh() + "，" + again, 2}
			default:
				fb = feedback{"再试一次", 2}
			}
		default:
			return
		}
		bump()
	}
	ui.OnCleanup(a.Hub.Subscribe(func(e input.Event) {
		if e.Kind != input.NoteOn || a.Page.Peek() != PageInterval || prefs.Peek().Mode == practice.Ear {
			return
		}
		onResult(quiz.OnNote(e.Midi))
	}))
	ui.Watch(func() Page { return a.Page.Get() }, func(p, _ Page) {
		if p == PageInterval {
			a.Actions = map[string]func(){"skip": next}
			a.OnSpace = playQuestion
		}
	})
	showOptions := ui.NewSignal(false)
	ui.Column().Style(sFill).Children(func() {
		a.header(func() string { return "音程" }, func(_ func() bool) {
			ui.Spacer()
			choice([]string{"弹出第二个音", "识别谱上音程", "听辨音程"}, func() int {
				for i, m := range practice.QuizModes {
					if m == prefs.Get().Mode {
						return i
					}
				}
				return 0
			}, func(i int) { update(func(p *intervalPrefs) { p.Mode = practice.QuizModes[i] }) }).Label("练习方式")
			ui.Button("").Tooltip("播放这道题（空格）").OnClick(playQuestion).Children(func() {
				ui.Text(func() string {
					if prefs.Get().Mode == practice.Ear {
						return "♪ 重播"
					}
					return "♪ 听一听"
				})
			})
			ui.PrimaryButton("下一题").Tooltip("下一题（⌘K）").OnClick(next)
			opt := ui.Button("音程选项").Tooltip("方向、和声音程、音程范围").OnClick(func() { showOptions.Set(!showOptions.Peek()) })
			ui.Popover(opt, showOptions, func(panel ui.Element) {
				panel.Label("音程选项").Style(s.Width(400), s.Padding(14, 18), s.Gap(8))
				ui.Text("方向").Style(sSection)
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, d := range []music.Direction{music.Up, music.Down} {
						chip(d.Zh(), func() bool { return containsDir(prefs.Get().Directions, d) }, func() {
							update(func(p *intervalPrefs) { p.Directions = toggleIn(p.Directions, d) })
						})
					}
					ui.Show(func() bool { return prefs.Get().Mode != practice.PlaySecond }, func() {
						chip("和声音程（同时响）", func() bool { return prefs.Get().Harmonic }, func() { update(func(p *intervalPrefs) { p.Harmonic = !p.Harmonic }) })
					})
				})
				ui.Text(func() string { return fmt.Sprintf("音程范围（%d）", len(prefs.Get().Enabled)) }).Style(sSection, s.PaddingTop(6))
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, iv := range music.Intervals {
						chip(iv.Zh(), func() bool { return containsIv(prefs.Get().Enabled, iv) }, func() {
							update(func(p *intervalPrefs) { p.Enabled = toggleIn(p.Enabled, iv) })
						})
					}
				})
			}, ui.Placement{Side: ui.SideBottom, Offset: 6})
			ui.Box().Style(s.Width(6))
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingX(20), s.PaddingBottom(12), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Height(72)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text(func() string {
						v.Get()
						set := a.Settings.Get()
						q := quiz.Question
						switch prefs.Get().Mode {
						case practice.NameShown:
							return "谱上是什么音程？选出名称，或弹出这两个音"
						case practice.Ear:
							return "听两个音，判断音程"
						}
						return fmt.Sprintf("从 %s %s弹一个%s", q.Root.Label(set.Naming, true), q.Direction.Zh(), q.Interval.Zh())
					}).Style(s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(cInk))
					ui.Text(func() string { v.Get(); return fb.text }).Style(s.FontSize(17), s.TextColor(func() s.Color { v.Get(); return feedbackColor(fb.kind) }))
				})
				stats(func() [][2]string {
					v.Get()
					acc, ok := quiz.Accuracy()
					return [][2]string{{"✓ 正确", fmt.Sprint(quiz.Correct)}, {"✗ 错误", fmt.Sprint(quiz.Wrong)}, {"正确率", percent(acc, ok)}, {"连对", fmt.Sprint(quiz.Streak)}}
				})
			})
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(cPaper), s.Radius(14), s.Padding(8)).Children(func() {
				a.grandStaffView(grandStaff{chords: func() []staffChord {
					v.Get()
					set := a.Settings.Get()
					q := quiz.Question
					var out []staffChord
					if solved != nil {
						out = append(out, staffChord{notes: []music.Spelled{solved.Root, solved.Second}, x: 0.02, kind: kindHit, clef: clefOf(solved.Clef)})
					}
					var wrong []music.Spelled
					if wrongKey >= 0 {
						wrong = []music.Spelled{music.FromMidi(wrongKey, set.PreferFlat)}
					}
					switch prefs.Get().Mode {
					case practice.PlaySecond:
						out = append(out, staffChord{notes: []music.Spelled{q.Root}, x: 0.3, kind: kindTarget, clef: clefOf(q.Clef), label: q.Root.Label(set.Naming, true)})
						if wrong != nil {
							out = append(out, staffChord{notes: wrong, x: 0.55, kind: kindWrong, clef: clefOf(q.Clef)})
						}
					case practice.NameShown:
						if prefs.Get().Harmonic {
							out = append(out, staffChord{notes: []music.Spelled{q.Root, q.Second}, x: 0.4, kind: kindTarget, clef: clefOf(q.Clef)})
						} else {
							out = append(out, staffChord{notes: []music.Spelled{q.Root}, x: 0.3, kind: kindTarget, clef: clefOf(q.Clef)},
								staffChord{notes: []music.Spelled{q.Second}, x: 0.5, kind: kindTarget, clef: clefOf(q.Clef)})
						}
						if wrong != nil {
							out = append(out, staffChord{notes: wrong, x: 0.75, kind: kindWrong, clef: clefOf(q.Clef)})
						}
					}
					return out
				}})
			})
			ui.Show(func() bool { return prefs.Get().Mode != practice.PlaySecond }, func() {
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.PaddingY(4)).Children(func() {
					ui.Dynamic(func() {
						for _, iv := range music.Intervals {
							if !containsIv(prefs.Get().Enabled, iv) {
								continue
							}
							ui.Button(iv.Zh()).Style(s.MinWidth(84)).Tooltip(iv.Short()).OnClick(func() { onResult(quiz.Answer(iv)) })
						}
					})
				})
			})
			ui.Show(func() bool { return prefs.Get().Mode != practice.Ear }, func() {
				a.keyboard(Keyboard{Lo: 36, Hi: 96, Height: 112,
					Marks: func() map[int]s.Color {
						v.Get()
						out := map[int]s.Color{}
						if prefs.Get().Mode == practice.PlaySecond {
							out[quiz.Question.Root.Midi()] = cAccentMark
						}
						if wrongKey >= 0 {
							out[wrongKey] = cWrong
						}
						return out
					},
					Glyphs: func() map[int]string {
						v.Get()
						if wrongKey >= 0 {
							return map[int]string{wrongKey: "✗"}
						}
						return nil
					},
				})
			})
		})
	})
}

func containsIv(xs []music.Interval, x music.Interval) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func containsDir(xs []music.Direction, x music.Direction) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// toggleIn adds x, or removes it unless it is the last.
func toggleIn[T comparable](xs []T, x T) []T {
	for i, v := range xs {
		if v == x {
			if len(xs) == 1 {
				return xs
			}
			return append(append([]T(nil), xs[:i]...), xs[i+1:]...)
		}
	}
	return append(xs, x)
}
