package app

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/input"
	"github.com/nimrc/piano-practice-desktop/internal/music"
)

// livePage is 实时: what is being played, named and on the staff.
func (a *App) livePage() {
	onsets := ui.NewSignalFunc(input.Onsets{Keep: 4}, func(x, y input.Onsets) bool { return false })
	ui.OnCleanup(a.Hub.Subscribe(func(e input.Event) { onsets.Set(onsets.Peek().On(e)) }))
	ui.Watch(func() Page { return a.Page.Get() }, func(p, _ Page) {
		if p == PageLive {
			a.Actions = map[string]func(){}
			a.OnSpace = nil
		}
	})
	shown := func() []int { return onsets.Get().Latest() }
	live := func() bool {
		sounding := a.Sounding.Get()
		for _, m := range shown() {
			if slices.Contains(sounding, m) {
				return true
			}
		}
		return false
	}
	spelled := func(ms []int) []music.Spelled {
		set := a.Settings.Get()
		ks := slices.Clone(ms)
		slices.Sort(ks)
		out := make([]music.Spelled, len(ks))
		for i, m := range ks {
			out[i] = music.FromMidi(m, set.PreferFlat)
		}
		return out
	}
	ui.Column().Style(sFill).Children(func() {
		a.header(func() string { return "实时" }, func(_ func() bool) {
			ui.Spacer()
			ui.Text(func() string {
				if a.Pedal.Get() {
					return "● 延音踏板"
				}
				return "○ 延音踏板"
			}).Label("延音踏板").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
				if a.Pedal.Get() {
					return cAccent
				}
				return cTertiary
			}), s.PaddingX(8))
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingX(20), s.PaddingBottom(12), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(24), s.Align(s.Center), s.Height(84)).Children(func() {
				ui.Show(func() bool { return len(shown()) > 0 }, func() {
					ui.Text(func() string {
						set := a.Settings.Get()
						var names []string
						for _, n := range spelled(shown()) {
							names = append(names, n.Label(set.Naming, true))
						}
						return strings.Join(names, "  ")
					}).Style(s.FontSize(48), s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
						if live() {
							return cInk
						}
						return cSecondary
					}))
				})
				ui.Column().Style(s.Gap(2)).Children(func() {
					chord := func() string {
						set := a.Settings.Get()
						return music.NameChord(shown(), set.Naming, set.PreferFlat)
					}
					ui.Text(func() string {
						sh := shown()
						if c := chord(); c != "" {
							return c
						}
						if len(sh) == 1 {
							n := music.FromMidi(sh[0], a.Settings.Get().PreferFlat)
							return music.Describe(n.Step(), music.AutoClef(sh[0]))
						}
						if len(sh) == 0 {
							return "弹 MIDI 键盘、点下面的屏幕琴键，或用电脑键盘 A S D F…"
						}
						return ""
					}).Style(s.FontSize(20), s.FontWeight(func() s.Weight {
						if len(shown()) == 0 {
							return s.Regular
						}
						return s.Semibold
					}), s.TextColor(func() s.Color {
						switch {
						case chord() != "":
							return cAccent
						case len(shown()) == 0:
							return cSecondary
						}
						return cText
					}))
					ui.Text(func() string {
						if chord() != "" {
							return fmt.Sprintf("%d 个音", len(shown()))
						}
						return ""
					}).Style(sMuted)
				})
			})
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(cPaper), s.Radius(14), s.Padding(8)).Children(func() {
				a.grandStaffView(grandStaff{chords: func() []staffChord {
					o := onsets.Get()
					var out []staffChord
					groups := o.Groups
					if len(groups) > 0 {
						prev := groups[:len(groups)-1]
						if len(prev) > 3 {
							prev = prev[len(prev)-3:]
						}
						for i, g := range prev {
							out = append(out, staffChord{notes: spelled(g), x: 0.06 + float32(i)*0.2, kind: kindQueue})
						}
					}
					if sh := shown(); len(sh) > 0 {
						k := kindTarget
						if live() {
							k = kindLive
						}
						out = append(out, staffChord{notes: spelled(sh), x: 0.78, kind: k})
					}
					return out
				}})
			})
			a.keyboard(Keyboard{Lo: 36, Hi: 96, Height: 120})
		})
	})
}
