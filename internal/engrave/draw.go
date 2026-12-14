package engrave

import (
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Family is the music font, registered by the app.
const Family = "Bravura"

type glyphKey struct {
	s      string
	size   float32
	italic bool
	music  bool
}

var (
	cacheMu sync.Mutex
	cache   = map[glyphKey][]ui.Glyph{}
)

func shaped(k glyphKey) []ui.Glyph {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if g, ok := cache[k]; ok {
		return g
	}
	f := ui.Font{Size: k.size, Italic: k.italic}
	if k.music {
		f.Family = Family
	}
	g := ui.Shape(k.s, f)
	cache[k] = g
	return g
}

// Paint says how to color the score.
type Paint struct {
	Ink style.Color
	// NoteColor overrides a note's color; ok false keeps Ink.
	NoteColor func(NoteKey) (style.Color, bool)
}

// Draw paints e with its origin at x, y; only what intersects clip.
func (e *Engraving) Draw(p *ui.Painter, x, y float32, clip ui.Rect, paint Paint) {
	for i := range e.Items {
		it := &e.Items[i]
		if it.Kind != KShape && (it.Y+y < clip.Y-it.Size-4*e.Space || it.Y+y > clip.Y+clip.H+it.Size+4*e.Space) {
			if it.Kind != KLine || (it.Y2+y < clip.Y-10 || it.Y+y > clip.Y+clip.H+10) {
				continue
			}
		}
		c := paint.Ink
		if it.HasNote && paint.NoteColor != nil {
			if nc, ok := paint.NoteColor(it.Note); ok {
				c = nc
			}
		}
		switch it.Kind {
		case KGlyph:
			g := shaped(glyphKey{s: string(it.R), size: it.Size, music: true})
			p.Glyphs(g, x+it.X, y+it.Y, c)
		case KText:
			g := shaped(glyphKey{s: it.Text, size: it.Size, italic: it.Italic})
			tx := x + it.X
			if it.Size > 2*e.Space && len(g) > 0 {
				last := g[len(g)-1]
				tx -= (last.X + last.Advance) / 2
			}
			p.Glyphs(g, tx, y+it.Y, c)
		case KLine:
			if it.Dashed {
				var path ui.Path
				path.MoveTo(x+it.X, y+it.Y).LineTo(x+it.X2, y+it.Y2)
				path.Dash(0, e.Space*0.6, e.Space*0.5)
				p.StrokePath(&path, it.W, c)
			} else {
				p.Line(x+it.X, y+it.Y, x+it.X2, y+it.Y2, it.W, c)
			}
		case KShape:
			var path ui.Path
			for _, op := range it.Ops {
				switch op.C {
				case 'M':
					path.MoveTo(x+op.P[0], y+op.P[1])
				case 'L':
					path.LineTo(x+op.P[0], y+op.P[1])
				case 'C':
					path.CubeTo(x+op.P[0], y+op.P[1], x+op.P[2], y+op.P[3], x+op.P[4], y+op.P[5])
				case 'Z':
					path.Close()
				}
			}
			p.FillPath(&path, c)
		}
	}
}
