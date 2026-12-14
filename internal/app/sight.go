package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/hostclock"
	"github.com/nimrc/piano-practice-desktop/internal/input"
	"github.com/nimrc/piano-practice-desktop/internal/music"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
)

// sightPrefs are 识谱's own preferences.
type sightPrefs struct {
	Clef        practice.ClefChoice
	Ranges      map[practice.ClefChoice][2]int
	Accidentals bool
	Key         string
	Mode        practice.SightMode
	Hint        bool
}

func newRand() *music.Rand { return music.NewRand(uint64(time.Now().UnixNano())) }

// stats is a row of practice counters.
func stats(items func() [][2]string) {
	ui.Row().Style(s.Gap(18), s.NoShrink(true)).Children(func() {
		ui.Dynamic(func() {
			for _, it := range items() {
				ui.Column().Style(s.Align(s.Center), s.MinWidth(56)).Children(func() {
					ui.Text(it[1]).Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(cInk))
					ui.Text(it[0]).Style(sSmall)
				})
			}
		})
	})
}

func percent(v float64, ok bool) string {
	if !ok {
		return "--"
	}
	return fmt.Sprintf("%d%%", int(v*100+0.5))
}

// feedback is a one-line verdict colored by how it went.
type feedback struct {
	text string
	kind int // 0 info, 1 correct, 2 wrong
}

func feedbackColor(k int) s.Color {
	switch k {
	case 1:
		return cCorrect
	case 2:
		return cWrong
	}
	return cInk
}

// sightPage is 识谱: play the note (interval, triad) on the staff.
func (a *App) sightPage() {
	var pr sightPrefs
	if !a.Store.Prefs("sight", &pr) {
		pr = sightPrefs{Clef: practice.TrebleClef, Key: "C", Mode: practice.Single}
	}
	if pr.Ranges == nil {
		pr.Ranges = map[practice.ClefChoice][2]int{}
	}
	prefs := ui.NewSignalFunc(pr, func(x, y sightPrefs) bool { return false })
	rangeOf := func(p sightPrefs) (int, int) {
		lo, hi := practice.DefaultRange(p.Clef)
		alo, ahi := practice.AllowedRange(p.Clef)
		if r, ok := p.Ranges[p.Clef]; ok && r[0] >= alo && r[1] <= ahi && r[1] > r[0] && music.IsWhiteKey(r[0]) && music.IsWhiteKey(r[1]) {
			lo, hi = r[0], r[1]
		}
		return lo, hi
	}
	v := ui.NewSignal(0)
	bump := func() { v.Update(func(x int) int { return x + 1 }) }
	var sess *practice.SightSession
	var fb feedback
	wrongKey := -1
	var flash *practice.Target
	rebuild := func() {
		p := prefs.Peek()
		lo, hi := rangeOf(p)
		cfg := practice.SightConfig{Clef: p.Clef, Low: lo, High: hi, Accidentals: p.Accidentals, Key: music.KeyByID(p.Key), Mode: p.Mode}
		sess = practice.NewSightSession(cfg, newRand(), func() int64 { return hostclock.Now() / 1e6 })
		wrongKey, flash = -1, nil
		if p.Mode == practice.Single {
			fb = feedback{"看谱弹出第一个音", 0}
		} else {
			fb = feedback{"看谱弹出目标" + p.Mode.Zh(), 0}
		}
		bump()
	}
	update := func(f func(*sightPrefs)) {
		p := prefs.Peek()
		f(&p)
		prefs.Set(p)
		a.Store.SavePrefs("sight", p)
		rebuild()
	}
	rebuild()
	c := ui.Current()
	label := func(ns []music.Spelled) string {
		var out []string
		for _, n := range ns {
			out = append(out, n.Label(a.Settings.Peek().Naming, true))
		}
		return strings.Join(out, " ")
	}
	ui.OnCleanup(a.Hub.Subscribe(func(e input.Event) {
		if e.Kind != input.NoteOn || a.Page.Peek() != PageSight {
			return
		}
		j := sess.OnNote(e.Midi)
		switch j.Kind {
		case practice.JudgeCorrect:
			t := j.Target
			flash, wrongKey = &t, -1
			fb = feedback{fmt.Sprintf("正确！%s · %d ms", label(t.Notes), j.ReactionMs), 1}
			at := v.Peek() + 1
			c.After(350*time.Millisecond, func() {
				if v.Peek() == at {
					flash = nil
					bump()
				}
			})
		case practice.JudgePartial:
			wrongKey = -1
			fb = feedback{fmt.Sprintf("已按对 %d/%d 个音，继续补齐", len(j.Target.Notes)-len(j.Remaining), len(j.Target.Notes)), 1}
		case practice.JudgeWrong:
			wrongKey = j.Played
			set := a.Settings.Peek()
			flat := prefs.Peek().Key != "" && music.KeyByID(prefs.Peek().Key).PreferFlat() || set.PreferFlat
			fb = feedback{"错音：你弹的是 " + music.MidiLabel(j.Played, set.Naming, flat) + "，再试一次", 2}
		}
		bump()
	}))
	listen := func() {
		var ms []int
		for _, n := range sess.Current().Notes {
			ms = append(ms, n.Midi())
		}
		a.Reference(ms, 900, 0)
	}
	skip := func() {
		sess.Skip()
		wrongKey = -1
		bump()
	}
	actions := map[string]func(){"skip": skip}
	ui.Watch(func() Page { return a.Page.Get() }, func(p, _ Page) {
		if p == PageSight {
			a.Actions = actions
			a.OnSpace = listen
		}
	})
	showOptions := ui.NewSignal(false)
	ui.Column().Style(sFill).Children(func() {
		a.header(func() string { return "识谱" }, func(_ func() bool) {
			ui.Spacer()
			choice([]string{"高音", "低音", "大谱表"}, func() int {
				for i, c := range practice.ClefChoices {
					if c == prefs.Get().Clef {
						return i
					}
				}
				return 0
			}, func(i int) { update(func(p *sightPrefs) { p.Clef = practice.ClefChoices[i] }) }).Label("谱号")
			toggleBtn := ui.Button("").Label("显示音名").Tooltip("在谱上和琴键上标出目标音").OnClick(func() {
				update(func(p *sightPrefs) { p.Hint = !p.Hint })
			})
			toggleBtn.Children(func() {
				ui.Text(func() string {
					if prefs.Get().Hint {
						return "✓ 显示音名"
					}
					return "显示音名"
				})
			})
			ui.Button("♪ 听目标音").Tooltip("听目标音（空格）").OnClick(listen)
			ui.Button("跳过").Tooltip("跳过这一题（⌘K）").OnClick(skip)
			opt := ui.Button("识谱选项").Tooltip("题型、调号、音域、升降号").OnClick(func() { showOptions.Set(!showOptions.Peek()) })
			ui.Popover(opt, showOptions, func(panel ui.Element) {
				panel.Label("识谱选项").Style(s.Width(380), s.Padding(14, 18), s.Gap(8))
				ui.Text("题型").Style(sSection)
				choice([]string{"单音", "双音", "三和弦"}, func() int {
					for i, m := range practice.SightModes {
						if m == prefs.Get().Mode {
							return i
						}
					}
					return 0
				}, func(i int) { update(func(p *sightPrefs) { p.Mode = practice.SightModes[i] }) }).Label("题型")
				ui.Text("调号").Style(sSection, s.PaddingTop(6))
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, k := range music.Keys {
						chip(k.Zh, func() bool { return prefs.Get().Key == k.ID }, func() { update(func(p *sightPrefs) { p.Key = k.ID }) })
					}
				})
				ui.Dynamic(func() {
					p := prefs.Get()
					alo, ahi := practice.AllowedRange(p.Clef)
					var whites []int
					for m := alo; m <= ahi; m++ {
						if music.IsWhiteKey(m) {
							whites = append(whites, m)
						}
					}
					lo, hi := rangeOf(p)
					idx := func(m int) float64 {
						for i, w := range whites {
							if w == m {
								return float64(i)
							}
						}
						return 0
					}
					naming := a.Settings.Get().Naming
					ui.Text(fmt.Sprintf("音域 %s – %s", music.MidiLabel(lo, naming, false), music.MidiLabel(hi, naming, false))).Style(sSection, s.PaddingTop(6))
					l, h := ui.NewSignal(idx(lo)), ui.NewSignal(idx(hi))
					ui.RangeSlider(l, h, 0, float64(len(whites)-1), 1).Label("音域").Style(s.Width(s.Fill)).OnChange(func() {
						nl, nh := whites[int(l.Peek()+0.5)], whites[int(h.Peek()+0.5)]
						if nh > nl {
							update(func(p *sightPrefs) { p.Ranges[p.Clef] = [2]int{nl, nh} })
						}
					})
				})
				settingRow("含升降号", "", func() {
					toggle("含升降号", func() bool { return prefs.Get().Accidentals }, func(on bool) { update(func(p *sightPrefs) { p.Accidentals = on }) })
				})
			}, ui.Placement{Side: ui.SideBottom, Offset: 6})
			ui.Box().Style(s.Width(6))
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingX(20), s.PaddingBottom(12), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Height(64)).Children(func() {
				ui.Text(func() string { v.Get(); return fb.text }).Style(s.FontSize(22), s.FontWeight(s.Semibold), s.Grow(1),
					s.TextColor(func() s.Color { v.Get(); return feedbackColor(fb.kind) }))
				stats(func() [][2]string {
					v.Get()
					avg := "--"
					if ms, ok := sess.AverageReactionMs(); ok {
						avg = fmt.Sprintf("%.1fs", float64(ms)/1000)
					}
					acc, ok := sess.Accuracy()
					return [][2]string{{"✓ 正确", fmt.Sprint(sess.Correct)}, {"✗ 错误", fmt.Sprint(sess.Wrong)}, {"正确率", percent(acc, ok)},
						{"连对", fmt.Sprint(sess.Streak)}, {"平均反应", avg}}
				})
			})
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(cPaper), s.Radius(14), s.Padding(8)).Children(func() {
				a.grandStaffView(grandStaff{
					chords: func() []staffChord {
						v.Get()
						p := prefs.Get()
						set := a.Settings.Get()
						t := sess.Current()
						var out []staffChord
						if flash != nil {
							out = append(out, staffChord{notes: flash.Notes, x: 0.02, kind: kindHit, clef: clefOf(flash.Clef)})
						}
						lb := ""
						if p.Hint {
							lb = label(t.Notes)
						}
						out = append(out, staffChord{notes: t.Notes, x: 0.2, kind: kindTarget, clef: clefOf(t.Clef), label: lb})
						if wrongKey >= 0 {
							flat := music.KeyByID(p.Key).PreferFlat() || set.PreferFlat
							out = append(out, staffChord{notes: []music.Spelled{music.FromMidi(wrongKey, flat)}, x: 0.34, kind: kindWrong, clef: clefOf(t.Clef)})
						}
						for i, q := range sess.Queue {
							if i == 0 {
								continue
							}
							out = append(out, staffChord{notes: q.Notes, x: 0.55 + float32(i-1)*0.17, kind: kindQueue, clef: clefOf(q.Clef)})
						}
						return out
					},
					fifths: func() int { return music.KeyByID(prefs.Get().Key).Fifths },
				})
			})
			ui.Text(func() string {
				v.Get()
				if !prefs.Get().Hint {
					return ""
				}
				t := sess.Current()
				var out []string
				for _, n := range t.Notes {
					out = append(out, music.Describe(n.Step(), t.Clef))
				}
				return strings.Join(out, " · ")
			}).Style(sMuted)
			a.keyboard(Keyboard{
				Height: 112,
				Range: func() (int, int) {
					lo, hi := practice.AllowedRange(prefs.Get().Clef)
					return min(36, lo), min(96, max(84, hi))
				},
				Marks: func() map[int]s.Color {
					v.Get()
					out := map[int]s.Color{}
					if prefs.Get().Hint {
						for m := range sess.Remaining() {
							out[m] = cAccentMark
						}
					}
					if wrongKey >= 0 {
						out[wrongKey] = cWrong
					}
					return out
				},
				Glyphs: func() map[int]string {
					v.Get()
					out := map[int]string{}
					if prefs.Get().Hint {
						for m := range sess.Remaining() {
							out[m] = "•"
						}
					}
					if wrongKey >= 0 {
						out[wrongKey] = "✗"
					}
					return out
				},
			})
		})
	})
}

// chip is a toggle shaped as a pill.
func chip(label string, on func() bool, click func()) {
	ui.Button(label).Label(label).Style(s.Dynamic(func() s.Attr {
		if on() {
			return s.Of(s.Background(cAccentDim), s.TextColor(cAccent), s.Radius(999))
		}
		return s.Of(s.Radius(999))
	})).OnClick(click)
}
