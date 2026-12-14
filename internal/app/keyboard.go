package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/music"
)

type keyRect struct {
	midi        int
	left, width float32
	black       bool
}

func layoutKeys(lo, hi int, width float32) []keyRect {
	whites := 0
	for m := lo; m <= hi; m++ {
		if music.IsWhiteKey(m) {
			whites++
		}
	}
	w := width / float32(max(1, whites))
	var out []keyRect
	wi := -1
	for m := lo; m <= hi; m++ {
		if music.IsWhiteKey(m) {
			wi++
			out = append(out, keyRect{m, float32(wi) * w, w, false})
		} else {
			bw := w * 0.62
			out = append(out, keyRect{m, float32(wi+1)*w - bw/2, bw, true})
		}
	}
	return out
}

func keyAt(x, y, h float32, keys []keyRect) int {
	if y < 0 || y > h {
		return -1
	}
	if y <= h*0.62 {
		for _, k := range keys {
			if k.black && x >= k.left && x <= k.left+k.width {
				return k.midi
			}
		}
	}
	for _, k := range keys {
		if !k.black && x >= k.left && x <= k.left+k.width {
			return k.midi
		}
	}
	return -1
}

// Keyboard is an on-screen piano from lo to hi. marks tints keys (a target,
// a wrong key); glyphs writes on them (finger numbers).
type Keyboard struct {
	Lo, Hi int
	// Range, when set, gives lo and hi instead.
	Range  func() (int, int)
	Marks  func() map[int]s.Color
	Glyphs func() map[int]string
	Height float32
}

func (a *App) keyboard(k Keyboard) ui.Element {
	if k.Height == 0 {
		k.Height = 120
	}
	span := func() (int, int) {
		if k.Range != nil {
			return k.Range()
		}
		return k.Lo, k.Hi
	}
	held := -1
	var el ui.Element
	release := func() {
		if held >= 0 {
			a.ScreenKeyUp(held)
			held = -1
		}
	}
	el = ui.Box().Style(s.Width(s.Fill), s.Height(k.Height)).Label("琴键").
		OnPointer(func(ev ui.PointerEvent) {
			r := el.Bounds()
			lo, hi := span()
			keys := layoutKeys(lo, hi, r.W)
			switch ev.Kind {
			case ui.PointerPress, ui.PointerMove:
				if ev.Kind == ui.PointerMove && held < 0 {
					return
				}
				m := keyAt(ev.X, ev.Y, r.H, keys)
				if m == held {
					return
				}
				release()
				if m >= 0 {
					held = m
					a.ScreenKeyDown(m)
				}
			case ui.PointerRelease, ui.PointerCancel:
				release()
			}
		}).
		Draw(func(p *ui.Painter, r ui.Rect) {
			sounding := map[int]bool{}
			for _, m := range a.Sounding.Peek() {
				sounding[m] = true
			}
			var marks map[int]s.Color
			if k.Marks != nil {
				marks = k.Marks()
			}
			var glyphs map[int]string
			if k.Glyphs != nil {
				glyphs = k.Glyphs()
			}
			naming := a.Settings.Peek().Naming
			lo, hi := span()
			keys := layoutKeys(lo, hi, r.W)
			bh := r.H * 0.62
			showAll := len(keys) > 0 && keys[0].width > 30
			for _, kr := range keys {
				if kr.black {
					continue
				}
				fill := cWhiteKey
				if c, ok := marks[kr.midi]; ok {
					fill = c
				} else if sounding[kr.midi] {
					fill = cAccent
				}
				box := ui.Rect{X: r.X + kr.left + 0.5, Y: r.Y, W: kr.width - 1, H: r.H}
				p.Fill(box, fill, 5)
				p.Border(box, cKeyLine, 1, 5)
				if kr.midi%12 == 0 || showAll {
					l := p.ShapeText(music.FromMidi(kr.midi, false).Label(naming, kr.midi%12 == 0), s.FontSize(10), 0)
					p.Text(l, box.X+(box.W-l.Width)/2, r.Y+r.H-l.Height-4, s.Hex("#555B66"))
				}
				if g, ok := glyphs[kr.midi]; ok {
					l := p.ShapeText(g, s.Of(s.FontSize(15), s.FontWeight(s.Bold)), 0)
					p.Text(l, box.X+(box.W-l.Width)/2, r.Y+bh+4, s.Hex("#222831"))
				}
			}
			for _, kr := range keys {
				if !kr.black {
					continue
				}
				fill := cBlackKey
				if c, ok := marks[kr.midi]; ok {
					fill = c
				} else if sounding[kr.midi] {
					fill = cAccent
				}
				p.Fill(ui.Rect{X: r.X + kr.left, Y: r.Y, W: kr.width, H: bh}, fill, 3)
				if g, ok := glyphs[kr.midi]; ok {
					l := p.ShapeText(g, s.Of(s.FontSize(12), s.FontWeight(s.Bold)), 0)
					p.Text(l, r.X+kr.left+(kr.width-l.Width)/2, r.Y+bh-l.Height-3, s.Hex("#FFFFFF"))
				}
			}
		})
	// Draw does not track what it reads.
	ui.Effect(func() {
		a.Sounding.Get()
		a.Settings.Get()
		span()
		if k.Marks != nil {
			k.Marks()
		}
		if k.Glyphs != nil {
			k.Glyphs()
		}
		el.Repaint()
	})
	return el
}

// computerKeys play from the computer's keyboard, as GarageBand's musical
// typing: A S D F G H J K L ; ' are white keys from C, W E T Y U O P black.
var computerKeys = map[ui.Key]int{
	ui.KeyA: 0, ui.KeyW: 1, ui.KeyS: 2, ui.KeyE: 3, ui.KeyD: 4, ui.KeyF: 5, ui.KeyT: 6, ui.KeyG: 7,
	ui.KeyY: 8, ui.KeyH: 9, ui.KeyU: 10, ui.KeyJ: 11, ui.KeyK: 12, ui.KeyO: 13, ui.KeyL: 14, ui.KeyP: 15,
	ui.KeySemicolon: 16, ui.KeyQuote: 17,
}
