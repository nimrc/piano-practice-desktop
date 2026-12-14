//go:build hands

// The robot hands use mechanical-pianist's planner and model, which have no
// license: they build only with -tags=hands (see README).

package app

import (
	"encoding/json"
	"log"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
	"github.com/nimrc/piano-practice-desktop/internal/score"
	"github.com/nimrc/piano-practice-desktop/internal/store"
	"github.com/nimrc/piano-practice-desktop/modules/hands"
)

type planState int

const (
	planIdle planState = iota
	planning
	planReady
	planFailed
)

// handsPiece is the piece as the robot hands plan it: the student's notes
// (teacher left out) at the piece's own tempo.
func handsPiece(sc *score.Score, secPerWhole float64) string {
	type note struct {
		Midi   int     `json:"midi"`
		Start  float64 `json:"start"`
		Dur    float64 `json:"dur"`
		Hand   string  `json:"hand"`
		Finger int     `json:"finger,omitempty"`
	}
	var notes []note
	for _, st := range sc.Steps {
		for _, n := range st.Notes {
			if n.Hand == score.Teacher || n.TieContinuation || n.Grace {
				continue
			}
			h := "R"
			if n.Hand == score.Left {
				h = "L"
			}
			nt := note{Midi: n.Midi, Start: st.Time, Dur: n.Duration, Hand: h}
			if n.Finger >= 1 && n.Finger <= 5 {
				nt.Finger = n.Finger
			}
			notes = append(notes, nt)
		}
	}
	b, _ := json.Marshal(map[string]any{"secPerWhole": secPerWhole, "notes": notes})
	return string(b)
}

// handsBuilt says the robot hands are in this build.
const handsBuilt = true

const handsMargin = 12

// handsWindow is the robot hands over the score during 示范 and the wait
// mode's hand preview: dragged anywhere over it by its title strip, tucked
// into the left or right edge, where a tab brings it back.
func (a *App) handsWindow(m *scoreModel, area ui.Reader[ui.Size]) {
	state := ui.NewSignal(planIdle)
	var view hands.View
	ensure := func() hands.View {
		if view == nil {
			v, err := hands.NewView()
			if err != nil {
				log.Printf("robot hands unavailable: %v", err)
				return nil
			}
			view = v
			v.OnPlanned(func(ok bool, msg string) {
				a.do(func() {
					if ok {
						state.Set(planReady)
					} else {
						log.Printf("robot hands not planned: %s", msg)
						state.Set(planFailed)
					}
				})
			})
		}
		return view
	}
	// Planned at the piece's own tempo; slower demos play the same motion
	// slower.
	ui.Watch(func() string {
		m.v.Get()
		if !a.Settings.Get().ShowHands || m.loaded == nil {
			return ""
		}
		return m.pieceKey + "|" + m.handChoice.Zh()
	}, func(key, _ string) {
		if key == "" {
			m.robot = nil
			if view != nil {
				view.Stop()
			}
			return
		}
		v := ensure()
		if v == nil {
			return
		}
		m.robot = v
		state.Set(planning)
		v.Load(handsPiece(m.loaded.Score, 60/float64(m.targetBpm())*float64(m.beatUnit())))
		m.previewRobot()
	})
	shown := func() bool {
		m.v.Get()
		return a.Settings.Get().ShowHands && m.robot != nil &&
			(m.act == demo || (m.previewHands && m.mode == practice.Wait && m.act == idle))
	}
	place := func() store.HandsPlace { return a.Settings.Get().HandsPlace }
	drag := ui.NewSignal(ui.Point{})
	var dragFrom ui.Point
	size := func() (float32, float32) {
		ar := area.Get()
		w := min(ar.Width*0.45, 480)
		return w, w / 2.1
	}
	pos := func() (float32, float32) {
		ar := area.Get()
		w, h := size()
		freeX, freeY := max(1, ar.Width-w-2*handsMargin), max(1, ar.Height-h-2*handsMargin)
		p, d := place(), drag.Get()
		x := min(ar.Width-0.4*w, max(-0.6*w, handsMargin+p.X*freeX+d.X))
		y := min(handsMargin+freeY, max(handsMargin, handsMargin+p.Y*freeY+d.Y))
		return x, y
	}
	settle := func() {
		ar := area.Peek()
		w, h := size()
		x, y := pos()
		freeX, freeY := max(1, ar.Width-w-2*handsMargin), max(1, ar.Height-h-2*handsMargin)
		dock := 0
		if x < -0.35*w {
			dock = -1
		} else if x+w > ar.Width+0.35*w {
			dock = 1
		}
		a.UpdateSettings(func(st *store.Settings) {
			st.HandsPlace = store.HandsPlace{X: min(1, max(0, (x-handsMargin)/freeX)), Y: min(1, max(0, (y-handsMargin)/freeY)), Dock: dock}
		})
		drag.Set(ui.Point{})
	}
	ui.Show(func() bool { return shown() && place().Dock == 0 }, func() {
		ui.Column().Style(s.Dynamic(func() s.Attr {
			w, h := size()
			x, y := pos()
			return s.Of(s.Position(s.Absolute), s.Left(x), s.Top(y), s.Width(w), s.Height(h+26), s.Radius(14),
				s.Background(s.Hex("#15110E")), s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Color: s.RGBA(0, 0, 0, 0.35)}), s.ZIndex(5))
		})).Label("机器手").Children(func() {
			ui.Row().Style(s.Height(26), s.PaddingX(10), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorGrab)).
				Tooltip("拖动移动；拖到边上可收起").
				OnPointer(func(ev ui.PointerEvent) {
					switch ev.Kind {
					case ui.PointerPress:
						dragFrom = ev.Window
					case ui.PointerMove:
						if ev.Button == 0 && dragFrom != (ui.Point{}) {
							drag.Set(ui.Point{X: ev.Window.X - dragFrom.X, Y: ev.Window.Y - dragFrom.Y})
						}
					case ui.PointerRelease, ui.PointerCancel:
						if dragFrom != (ui.Point{}) {
							dragFrom = ui.Point{}
							settle()
						}
					}
				}).Children(func() {
				ui.Text("机器手").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#CFC8BF")))
				ui.Text(func() string {
					switch state.Get() {
					case planning:
						return "指法规划中…"
					case planFailed:
						return "这首没能规划出指法"
					}
					return ""
				}).Style(s.FontSize(11), s.TextColor(s.Hex("#9A928A")))
				ui.Spacer()
				ui.Button("⇥").Label("收起机器手").Tooltip("收起到边上").Style(s.Height(20), s.PaddingX(6), s.FontSize(11)).OnClick(func() {
					ar := area.Peek()
					x, _ := pos()
					w, _ := size()
					dock := 1
					if x+w/2 < ar.Width/2 {
						dock = -1
					}
					a.UpdateSettings(func(st *store.Settings) { st.HandsPlace.Dock = dock })
				})
			})
			ui.Dynamic(func() {
				if m.robot != nil && view != nil {
					ui.NativeView(view).Style(s.Width(s.Fill), s.Grow(1), s.Radius(14))
				}
			})
		})
	})
	ui.Show(func() bool { return shown() && place().Dock != 0 }, func() {
		ui.Button("").Label("展开机器手").Tooltip("展开机器手").Style(s.Dynamic(func() s.Attr {
			ar := area.Get()
			_, h := size()
			freeY := max(1, ar.Height-h-2*handsMargin)
			y := handsMargin + place().Y*freeY + (h-76)/2
			x := float32(0)
			if place().Dock > 0 {
				x = ar.Width - 28
			}
			return s.Of(s.Position(s.Absolute), s.Left(x), s.Top(y), s.Width(28), s.Height(76), s.ZIndex(5))
		})).OnClick(func() { a.UpdateSettings(func(st *store.Settings) { st.HandsPlace.Dock = 0 }) }).Children(func() {
			ui.Text(func() string {
				if place().Dock > 0 {
					return "‹"
				}
				return "›"
			})
		})
	})
}
