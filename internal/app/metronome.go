package app

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/hostclock"
	"github.com/nimrc/piano-practice-desktop/internal/input"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
	"github.com/nimrc/piano-practice-desktop/internal/store"
)

type metronomePrefs struct {
	Bpm, Beats, Unit int
	Accent, Detect   bool
	Subdivision      int
}

var bpmPresets = []int{60, 72, 80, 92, 100, 120}

// metronomePage is 节拍器: clicks, tap tempo and how far off the beat
// each key lands.
func (a *App) metronomePage() {
	pr := metronomePrefs{Bpm: 80, Beats: 4, Unit: 4, Accent: true, Detect: true, Subdivision: 1}
	a.Store.Prefs("metronome", &pr)
	pr.Bpm = min(practice.TapMax, max(practice.TapMin, pr.Bpm))
	pr.Beats = min(12, max(1, pr.Beats))
	prefs := ui.NewSignalFunc(pr, func(x, y metronomePrefs) bool { return false })
	running := ui.NewSignal(false)
	hits := ui.NewSignalFunc[[]practice.RhythmHit](nil, func(x, y []practice.RhythmHit) bool { return false })
	tap := &practice.TapTempo{}
	restart := func() {
		if running.Peek() {
			p := prefs.Peek()
			a.Engine.UpdateMetronome(float64(p.Bpm), p.Beats, p.Accent)
		}
	}
	update := func(f func(*metronomePrefs)) {
		p := prefs.Peek()
		f(&p)
		p.Bpm = min(practice.TapMax, max(practice.TapMin, p.Bpm))
		p.Beats = min(12, max(1, p.Beats))
		prefs.Set(p)
		a.Store.SavePrefs("metronome", p)
		restart()
	}
	toggleRun := func() {
		if running.Peek() {
			a.Engine.StopMetronome()
			running.Set(false)
			return
		}
		p := prefs.Peek()
		a.Engine.StartMetronome(float64(p.Bpm), p.Beats, p.Accent, nil)
		hits.Set(nil)
		running.Set(true)
	}
	ui.OnCleanup(a.Hub.Subscribe(func(e input.Event) {
		p := prefs.Peek()
		if e.Kind != input.NoteOn || !running.Peek() || !p.Detect || a.Page.Peek() != PageMetronome {
			return
		}
		pos, ok := a.Engine.BeatAt(e.Time)
		if !ok || pos < -0.5 {
			return
		}
		h := append(hits.Peek(), practice.Deviation(pos, 60000/float64(p.Bpm), p.Subdivision))
		if len(h) > 12 {
			h = h[len(h)-12:]
		}
		hits.Set(h)
	}))
	ui.Watch(func() Page { return a.Page.Get() }, func(p, _ Page) {
		if p == PageMetronome {
			a.Actions = map[string]func(){
				"start":  toggleRun,
				"faster": func() { update(func(x *metronomePrefs) { x.Bpm++ }) },
				"slower": func() { update(func(x *metronomePrefs) { x.Bpm-- }) },
			}
			a.OnSpace = toggleRun
		} else if running.Peek() {
			a.Engine.StopMetronome()
			running.Set(false)
		}
	})
	sigs := [][2]int{{2, 4}, {3, 4}, {4, 4}, {6, 8}}
	showOptions := ui.NewSignal(false)
	ui.Column().Style(sFill).Children(func() {
		a.header(func() string { return "节拍器" }, func(_ func() bool) {
			ui.Spacer()
			choice([]string{"2/4", "3/4", "4/4", "6/8"}, func() int {
				p := prefs.Get()
				for i, sg := range sigs {
					if sg[0] == p.Beats && sg[1] == p.Unit {
						return i
					}
				}
				return -1
			}, func(i int) { update(func(x *metronomePrefs) { x.Beats, x.Unit = sigs[i][0], sigs[i][1] }) }).Label("拍号")
			ui.PrimaryButton("").Style(s.MinWidth(72)).Tooltip("开始 / 停止（空格）").OnClick(toggleRun).Children(func() {
				ui.Text(func() string {
					if running.Get() {
						return "停止"
					}
					return "开始"
				}).Style(s.FontWeight(s.Semibold))
			})
			opt := ui.Button("节拍器选项").Tooltip("拍数、拍子单位、重音、节奏检测").OnClick(func() { showOptions.Set(!showOptions.Peek()) })
			ui.Popover(opt, showOptions, func(panel ui.Element) {
				panel.Label("节拍器选项").Style(s.Width(360), s.Padding(14, 18), s.Gap(4))
				settingRow("每小节拍数", "", func() {
					stepper(func() int { return prefs.Get().Beats }, func(v int) { update(func(x *metronomePrefs) { x.Beats = v }) }, 1, 12, 1, "%d")
				})
				settingRow("以几分音符为一拍", "", func() {
					units := []int{2, 4, 8}
					choice([]string{"2 分", "4 分", "8 分"}, func() int {
						for i, u := range units {
							if u == prefs.Get().Unit {
								return i
							}
						}
						return 1
					}, func(i int) { update(func(x *metronomePrefs) { x.Unit = units[i] }) }).Label("拍子单位")
				})
				settingRow("首拍重音", "", func() {
					toggle("首拍重音", func() bool { return prefs.Get().Accent }, func(v bool) { update(func(x *metronomePrefs) { x.Accent = v }) })
				})
				settingRow("节奏检测", "比较按键和拍点，显示快慢多少毫秒", func() {
					toggle("节奏检测", func() bool { return prefs.Get().Detect }, func(v bool) { update(func(x *metronomePrefs) { x.Detect = v }) })
				})
				ui.Show(func() bool { return prefs.Get().Detect }, func() {
					settingRow("对齐到", "", func() {
						subs := []int{1, 2, 4}
						choice([]string{"每拍", "半拍", "1/4 拍"}, func() int {
							for i, u := range subs {
								if u == prefs.Get().Subdivision {
									return i
								}
							}
							return 0
						}, func(i int) { update(func(x *metronomePrefs) { x.Subdivision = subs[i] }) }).Label("对齐到")
					})
				})
			}, ui.Placement{Side: ui.SideBottom, Offset: 6})
			ui.Box().Style(s.Width(6))
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingX(20), s.PaddingBottom(12), s.Gap(12)).Children(func() {
			// The two cards, equal in height, centred in the room above the keys.
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Justify(s.Center)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Stretch)).Children(func() {
					// Tempo.
					ui.Column().Style(sCard, s.Grow(1.3), s.Basis(0), s.Gap(16), s.Padding(24)).Children(func() {
						ui.Row().Style(s.Align(s.End), s.Gap(4)).Children(func() {
							ui.Text("♩ =").Style(s.FontSize(24), s.TextColor(cSecondary), s.PaddingBottom(18), s.NoWrap(true))
							ui.Text(func() string { return fmt.Sprint(prefs.Get().Bpm) }).Label("速度").Style(s.FontSize(104), s.FontWeight(s.Light), s.TextColor(cInk))
							ui.Text(func() string { p := prefs.Get(); return fmt.Sprintf(" · %d/%d", p.Beats, p.Unit) }).Style(s.FontSize(24), s.TextColor(cSecondary), s.PaddingBottom(18), s.NoWrap(true))
							ui.Spacer()
							ui.Button("打拍测速").Tooltip("跟着心里的拍子连点几下").OnClick(func() {
								if b, ok := tap.Tap(store.NowMs()); ok {
									update(func(x *metronomePrefs) { x.Bpm = b })
								}
							})
						})
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							step := func(d int) {
								label := fmt.Sprintf("+%d", d)
								if d < 0 {
									label = fmt.Sprintf("−%d", -d)
								}
								ui.Button(label).Style(s.MinWidth(44)).OnClick(func() { update(func(x *metronomePrefs) { x.Bpm += d }) })
							}
							step(-5)
							step(-1)
							bpm := ui.NewSignal(float64(prefs.Peek().Bpm))
							ui.Watch(func() int { return prefs.Get().Bpm }, func(b, _ int) { bpm.Set(float64(b)) })
							ui.Slider(bpm, practice.TapMin, practice.TapMax).Label("速度").Style(s.Grow(1)).OnChange(func() {
								update(func(x *metronomePrefs) { x.Bpm = int(math.Round(bpm.Peek())) })
							})
							step(1)
							step(5)
						})
						ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
							for _, b := range bpmPresets {
								chip(fmt.Sprint(b), func() bool { return prefs.Get().Bpm == b }, func() { update(func(x *metronomePrefs) { x.Bpm = b }) })
							}
						})
					})
					// Beats and rhythm.
					ui.Column().Style(sCard, s.Grow(1), s.Basis(0), s.Gap(14), s.Padding(24)).Children(func() {
						var lights ui.Element
						lights = ui.Box().Label("拍点").Style(s.Width(s.Fill), s.Height(56)).Draw(func(p *ui.Painter, r ui.Rect) {
							pr := prefs.Peek()
							pos := -1.0
							if running.Peek() {
								if b, ok := a.Engine.BeatAt(hostclock.Now()); ok {
									pos = b
								}
								p.RepaintNext()
							}
							idx, phase := -1, 1.0
							if pos >= 0 {
								idx = int(math.Floor(pos)) % pr.Beats
								phase = pos - math.Floor(pos)
							}
							gap := float32(12)
							d := min(52, (r.W-gap*float32(pr.Beats-1))/float32(pr.Beats))
							for i := 0; i < pr.Beats; i++ {
								down := i == 0 && pr.Accent
								size := d
								if !down {
									size = d * 0.76
								}
								cx := r.X + float32(i)*(d+gap) + d/2
								cy := r.Y + r.H/2
								col := cChip
								if i == idx {
									col = cAccent.Alpha(0.35)
									if phase < 0.25 {
										col = cAccent
									}
								}
								var path ui.Path
								path.Circle(cx, cy, size/2)
								p.FillPath(&path, col)
								if down {
									var ring ui.Path
									ring.Circle(cx, cy, size/2-1.5)
									p.StrokePath(&ring, 3, cInk.Alpha(0.6))
								}
							}
						})
						ui.Effect(func() { prefs.Get(); running.Get(); lights.Repaint() })
						ui.Show(func() bool { return prefs.Get().Detect }, func() {
							ui.Text(func() string {
								h := hits.Get()
								if len(h) > 0 {
									return h[len(h)-1].Verdict()
								}
								if running.Get() {
									return "跟着拍子弹任意键"
								}
								return "开始节拍器后弹键"
							}).Style(s.FontSize(30), s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
								h := hits.Get()
								if len(h) == 0 {
									return cInk
								}
								d := math.Abs(h[len(h)-1].DeviationMs)
								switch {
								case d <= practice.OnTimeMs:
									return cCorrect
								case d <= 60:
									return cMissed
								}
								return cWrong
							}))
							ui.Text(func() string {
								h := hits.Get()
								if len(h) == 0 {
									return ""
								}
								var mean, spread float64
								for _, x := range h {
									mean += x.DeviationMs
									spread += math.Abs(x.DeviationMs)
								}
								mean /= float64(len(h))
								spread /= float64(len(h))
								dir := "慢"
								if mean < 0 {
									dir = "快"
								}
								return fmt.Sprintf("最近 %d 次：平均 %s %d ms，平均偏差 %d ms", len(h), dir, int(math.Round(math.Abs(mean))), int(math.Round(spread)))
							}).Style(sMuted)
							var strip ui.Element
							strip = ui.Box().Label("节奏偏移").Style(s.Width(s.Fill), s.Height(64)).Draw(func(p *ui.Painter, r ui.Rect) {
								h := hits.Peek()
								mid := r.X + r.W/2
								p.Line(mid, r.Y, mid, r.Y+r.H, 2, cTertiary)
								for i, x := range h {
									px := mid + float32(math.Max(-1, math.Min(1, x.DeviationMs/150)))*(r.W/2-10)
									py := r.Y + r.H*float32(i+1)/float32(len(h)+1)
									col := cWrong
									if math.Abs(x.DeviationMs) <= practice.OnTimeMs {
										col = cCorrect
									} else if x.DeviationMs < 0 {
										col = cMissed
									}
									var dot ui.Path
									dot.Circle(px, py, 4)
									p.FillPath(&dot, col)
								}
							})
							ui.Effect(func() { hits.Get(); strip.Repaint() })
							ui.Text("← 快 · 慢 →（边缘 ±150 ms）").Style(sSmall, s.AlignSelf(s.Center))
						})
						ui.Show(func() bool { return !prefs.Get().Detect }, func() {
							ui.Text("节奏检测已关闭（节拍器选项里可开）").Style(sMuted)
						})
					})
				})
			})
			a.keyboard(Keyboard{Lo: 48, Hi: 72, Height: 104})
		})
	})
}
