package app

import (
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/engrave"
	"github.com/nimrc/piano-practice-desktop/internal/music"
)

// noteKind is how a chord on the drill staff is drawn.
type noteKind int

const (
	kindTarget noteKind = iota
	kindLive
	kindQueue
	kindHit
	kindWrong
)

// staffChord is notes drawn at x (0–1 across the note area), each on its
// clef's staff (clef, or the staff its pitch belongs on).
type staffChord struct {
	notes []music.Spelled
	x     float32
	kind  noteKind
	clef  *music.Clef
	label string
}

func clefOf(c music.Clef) *music.Clef { return &c }

// grandStaff is the drill staff of 实时, 识谱 and 音程, drawn with Bravura.
type grandStaff struct {
	chords func() []staffChord
	only   func() *music.Clef // one staff instead of both
	fifths func() int
}

var (
	glyphMu    sync.Mutex
	glyphCache = map[[2]float32]map[rune][]ui.Glyph{}
)

func musicGlyph(r rune, size float32) []ui.Glyph {
	glyphMu.Lock()
	defer glyphMu.Unlock()
	k := [2]float32{size, 0}
	m := glyphCache[k]
	if m == nil {
		m = map[rune][]ui.Glyph{}
		glyphCache[k] = m
	}
	if g, ok := m[r]; ok {
		return g
	}
	g := ui.Shape(string(r), ui.Font{Family: engrave.Family, Size: size})
	m[r] = g
	return g
}

const (
	rGClef   = ''
	rFClef   = ''
	rBrace   = ''
	rHead    = ''
	rFlat    = ''
	rNatural = ''
	rSharp   = ''
	rDSharp  = ''
	rDFlat   = ''
)

// bassGap is how many steps lower the bass staff sits than its pitches
// would put it, to part the staves.
const bassGap = 6

func (a *App) grandStaffView(g grandStaff) ui.Element {
	var el ui.Element
	el = ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(180)).Label("五线谱").Draw(func(p *ui.Painter, r ui.Rect) {
		a.drawStaff(p, r, g)
	})
	ui.Effect(func() {
		g.chords()
		if g.only != nil {
			g.only()
		}
		if g.fifths != nil {
			g.fifths()
		}
		a.Settings.Get()
		el.Repaint()
	})
	return el
}

func (a *App) drawStaff(p *ui.Painter, r ui.Rect, g grandStaff) {
	chords := g.chords()
	var only *music.Clef
	if g.only != nil {
		only = g.only()
	}
	fifths := 0
	if g.fifths != nil {
		fifths = g.fifths()
	}
	treble, bass := only == nil || *only == music.Treble, only == nil || *only == music.Bass
	// u is a vertical position in steps: the treble's own, the bass's
	// moved down by bassGap.
	u := func(step int, c music.Clef) int {
		if c == music.Bass {
			return step - bassGap
		}
		return step
	}
	clefFor := func(ch staffChord, n music.Spelled) music.Clef {
		if ch.clef != nil {
			return *ch.clef
		}
		if only != nil {
			return *only
		}
		return music.AutoClefOf(n)
	}
	top, bottom := 10, -10-bassGap
	if !bass {
		bottom = 2
	}
	if !treble {
		top = -2 - bassGap
	}
	hi, lo := top+6, bottom-6
	for _, ch := range chords {
		for _, n := range ch.notes {
			v := u(n.Step(), clefFor(ch, n))
			hi, lo = max(hi, v+5), min(lo, v-5)
		}
		if ch.label != "" {
			hi += 3
		}
	}
	// Space per step, fitting the height and a sensible width.
	half := min(r.H/float32(hi-lo+2), 9)
	sp := 2 * half
	cy := r.Y + r.H/2
	mid := float32(hi+lo) / 2
	y := func(v int) float32 { return cy - (float32(v)-mid)*half }
	ink, line := cMusic, cMusic.Alpha(0.55)
	width := min(r.W, 70*sp)
	left := r.X + (r.W-width)/2 + 2*sp
	right := r.X + (r.W+width)/2 - sp
	staves := []music.Clef{}
	if treble {
		staves = append(staves, music.Treble)
	}
	if bass {
		staves = append(staves, music.Bass)
	}
	em := 4 * sp
	for _, c := range staves {
		b, t := music.StaffRange(c)
		for st := b; st <= t; st += 2 {
			p.Line(left, y(u(st, c)), right, y(u(st, c)), 1.2, line)
		}
		clefR, clefStep := rGClef, 4
		if c == music.Bass {
			clefR, clefStep = rFClef, -4
		}
		p.Glyphs(musicGlyph(clefR, em), left+0.6*sp, y(u(clefStep, c)), ink)
		acc := rSharp
		if fifths < 0 {
			acc = rFlat
		}
		for i, st := range music.SignatureSteps(fifths, c) {
			p.Glyphs(musicGlyph(acc, em), left+3.6*sp+float32(i)*1.1*sp, y(u(st, c)), ink)
		}
	}
	yTop := y(u(top, staves[0]))
	if len(staves) == 1 {
		b, t := music.StaffRange(staves[0])
		yTop = y(u(t, staves[0]))
		bottom = u(b, staves[0])
	}
	yBot := y(bottom)
	p.Line(left, yTop, left, yBot, 1.4, ink)
	p.Line(right-0.6*sp, yTop, right-0.6*sp, yBot, 1.2, ink)
	p.Line(right, yTop, right, yBot, 3, ink)
	if len(staves) == 2 {
		h := yBot - yTop
		p.Glyphs(musicGlyph(rBrace, h), left-0.9*sp, yBot, ink)
	}
	keyW := float32(len(music.SignatureSteps(fifths, music.Treble))) * 1.1 * sp
	start, end := left+5.5*sp+keyW, right-6*sp
	if a.Settings.Peek().ShowLandmarks {
		for _, lm := range music.Landmarks {
			if (lm.Clef == music.Treble && !treble) || (lm.Clef == music.Bass && !bass) {
				continue
			}
			ly := y(u(lm.Note.Step(), lm.Clef))
			var path ui.Path
			path.MoveTo(start-sp, ly).LineTo(right-3.2*sp, ly)
			path.Dash(0, 4, 5)
			p.StrokePath(&path, 1.1, cMissed.Alpha(0.5))
			l := p.ShapeText(lm.Note.Label(music.Letter, true), s.Of(s.FontSize(9), s.FontWeight(s.Bold)), 0)
			p.Fill(ui.Rect{X: right - 3*sp, Y: ly - 7, W: 2.4 * sp, H: 14}, cMissed.Alpha(0.14), 4)
			p.Text(l, right-3*sp+(2.4*sp-l.Width)/2, ly-l.Height/2, cMissed.Alpha(0.9))
		}
	}
	for _, ch := range chords {
		col := ink
		switch ch.kind {
		case kindLive:
			col = cAccent
		case kindQueue:
			col = ink.Alpha(0.35)
		case kindHit:
			col = cCorrect
		case kindWrong:
			col = cWrong
		}
		x := start + ch.x*(end-start)
		groups := map[music.Clef][]music.Spelled{}
		for _, n := range ch.notes {
			c := clefFor(ch, n)
			groups[c] = append(groups[c], n)
		}
		labelY := float32(0)
		for _, c := range []music.Clef{music.Treble, music.Bass} {
			ns := groups[c]
			if len(ns) == 0 {
				continue
			}
			ext := a.drawStaffChord(p, ns, x, c, col, ch.kind, sp, em, fifths, func(st int) float32 { return y(u(st, c)) })
			if c == music.Treble || labelY == 0 {
				labelY = ext
			}
		}
		if ch.label != "" {
			l := p.ShapeText(ch.label, s.Of(s.FontSize(13), s.FontWeight(s.Semibold)), 0)
			ly := labelY - l.Height - 6
			if groups[music.Treble] == nil {
				ly = labelY + 6
			}
			p.Text(l, x-l.Width/2, ly, col)
		}
	}
}

// drawStaffChord engraves one staff's part of a chord and returns its
// top (treble) or bottom (bass) edge.
func (a *App) drawStaffChord(p *ui.Painter, notes []music.Spelled, x float32, c music.Clef, col s.Color, kind noteKind, sp, em float32, fifths int, y func(int) float32) float32 {
	steps := make([]int, len(notes))
	sum := 0
	for i, n := range notes {
		steps[i] = n.Step()
		sum += steps[i]
	}
	// Low to high.
	for i := range steps {
		for j := i + 1; j < len(steps); j++ {
			if steps[j] < steps[i] {
				steps[i], steps[j] = steps[j], steps[i]
				notes[i], notes[j] = notes[j], notes[i]
			}
		}
	}
	up := float32(sum)/float32(len(steps)) < float32(music.MiddleStep(c))
	headW := 1.18 * sp
	shift := make([]float32, len(notes))
	for k := 1; k < len(notes); k++ {
		i, prev := k, k-1
		if !up {
			i, prev = len(notes)-1-k, len(notes)-k
		}
		if abs(steps[i]-steps[prev]) == 1 && shift[prev] == 0 {
			if up {
				shift[i] = headW
			} else {
				shift[i] = -headW
			}
		}
	}
	minS, maxS := float32(0), float32(0)
	for _, v := range shift {
		minS, maxS = min(minS, v), max(maxS, v)
	}
	hx := x - headW/2
	ledgers := map[int]bool{}
	for _, st := range steps {
		for _, l := range music.LedgerSteps(st, c) {
			ledgers[l] = true
		}
	}
	for l := range ledgers {
		p.Line(hx-0.4*sp+minS, y(l), hx+headW+0.4*sp+maxS, y(l), 1.4, col)
	}
	col2, lastAcc := 0, 1<<30
	for i := len(notes) - 1; i >= 0; i-- {
		n := notes[i]
		if n.Accidental == music.AccidentalForLetter(fifths, n.Letter) {
			continue
		}
		if lastAcc-steps[i] < 6 {
			col2++
		} else {
			col2 = 0
		}
		lastAcc = steps[i]
		r := map[int]rune{-2: rDFlat, -1: rFlat, 0: rNatural, 1: rSharp, 2: rDSharp}[n.Accidental]
		p.Glyphs(musicGlyph(r, em), hx+minS-1.3*sp-float32(col2)*1.1*sp, y(steps[i]), col)
	}
	topY, botY := y(steps[len(steps)-1]), y(steps[0])
	stemLen := 3.5 * sp
	if up {
		sx := hx + headW - 0.06*sp
		p.Line(sx, botY-0.2*sp, sx, topY-stemLen, 1.3, col)
	} else {
		sx := hx + 0.06*sp
		p.Line(sx, topY+0.2*sp, sx, botY+stemLen, 1.3, col)
	}
	for i := range notes {
		cx, cyy := hx+shift[i], y(steps[i])
		if kind == kindLive || kind == kindHit {
			p.Fill(ui.Rect{X: cx - 0.35*sp, Y: cyy - 0.85*sp, W: headW + 0.7*sp, H: 1.7 * sp}, col.Alpha(0.18), sp)
		}
		p.Glyphs(musicGlyph(rHead, em), cx, cyy, col)
		if kind == kindWrong {
			gx := cx + headW + 0.5*sp
			p.Line(gx, cyy-0.5*sp, gx+sp, cyy+0.5*sp, 2.2, col)
			p.Line(gx, cyy+0.5*sp, gx+sp, cyy-0.5*sp, 2.2, col)
		}
	}
	if c == music.Treble {
		if up {
			return topY - stemLen
		}
		return topY - 0.6*sp
	}
	if up {
		return botY + 0.6*sp
	}
	return botY + stemLen
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
