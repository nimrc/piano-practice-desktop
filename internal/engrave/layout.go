package engrave

import (
	"math"
	"slices"
	"sort"
	"strconv"

	"github.com/nimrc/piano-practice-desktop/internal/music"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

type Kind uint8

const (
	KGlyph Kind = iota
	KLine
	KShape
	KText
)

// Op is a path command: 'M' x y, 'L' x y, 'C' c1 c2 p, 'Z'.
type Op struct {
	C byte
	P [6]float32
}

// NoteKey names a printed note: its measure, its onset in ticks from the
// measure start, and its sounding pitch.
type NoteKey struct{ Measure, Tick, Midi int }

// Ticks per whole note.
const TicksPerWhole = 3840

func Tick(wholes float64) int { return int(math.Round(wholes * TicksPerWhole)) }

type Item struct {
	Kind    Kind
	R       rune
	Size    float32 // glyph em or text size
	X, Y    float32
	X2, Y2  float32
	W       float32 // line width
	Ops     []Op
	Text    string
	Italic  bool
	Note    NoteKey
	HasNote bool
	Dashed  bool
}

type Rect struct{ X, Y, W, H float32 }

func (r Rect) Contains(x, y float32) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

type Onset struct {
	Tick int
	X    float32
}

type MeasureBox struct {
	Index  int
	X0, X1 float32
	Onsets []Onset
}

type System struct {
	Top, Bottom float32 // of the staves
	Measures    []MeasureBox
}

type Engraving struct {
	Width, Height float32
	Space         float32
	Items         []Item
	Systems       []System
}

type Options struct {
	Width       float32
	Space       float32 // staff space in DIPs
	ShowTeacher bool
	Title       bool
}

// Cursor is the box over measure's onset at tick (or the last before it).
func (e *Engraving) Cursor(measure, tick int) (Rect, bool) {
	for _, s := range e.Systems {
		for _, m := range s.Measures {
			if m.Index != measure || len(m.Onsets) == 0 {
				continue
			}
			x := m.Onsets[0].X
			for _, o := range m.Onsets {
				if o.Tick <= tick {
					x = o.X
				}
			}
			sp := e.Space
			return Rect{x - 0.6*sp, s.Top - 1.5*sp, wBlack*sp + 1.2*sp, s.Bottom - s.Top + 3*sp}, true
		}
	}
	return Rect{}, false
}

// MeasureAt is the measure under x, y.
func (e *Engraving) MeasureAt(x, y float32) (int, bool) {
	for _, s := range e.Systems {
		if y < s.Top-3*e.Space || y > s.Bottom+3*e.Space {
			continue
		}
		for _, m := range s.Measures {
			if x >= m.X0 && x < m.X1 {
				return m.Index, true
			}
		}
	}
	return 0, false
}

// MeasureRects are the boxes of measures lo..hi, one per system they span.
func (e *Engraving) MeasureRects(lo, hi int) []Rect {
	var out []Rect
	for _, s := range e.Systems {
		var r *Rect
		for _, m := range s.Measures {
			if m.Index < lo || m.Index > hi {
				continue
			}
			if r == nil {
				out = append(out, Rect{m.X0, s.Top - e.Space, m.X1 - m.X0, s.Bottom - s.Top + 2*e.Space})
				r = &out[len(out)-1]
			} else {
				r.W = m.X1 - r.X
			}
		}
	}
	return out
}

type staffRef struct{ part, staff int }

type clefInfo struct {
	sign   string
	line   int
	bottom int // staff step of the bottom line
}

func clefOf(c score.Clef) clefInfo {
	switch c.Sign {
	case "F":
		l := c.Line
		if l == 0 {
			l = 4
		}
		return clefInfo{"F", l, -4 - (l-1)*2}
	case "C":
		l := c.Line
		if l == 0 {
			l = 3
		}
		return clefInfo{"C", l, -(l - 1) * 2}
	}
	l := c.Line
	if l == 0 {
		l = 2
	}
	return clefInfo{"G", l, 4 - (l-1)*2}
}

type measureInfo struct {
	clefs   map[staffRef]clefInfo // at the start
	changed map[staffRef]bool     // clef differs from the previous measure's end
	fifths  map[int]int
	keyNew  bool
	time    score.TimeSignature
	timeNew bool
	onsets  []int // ticks, ascending, with the measure end last
	accAt   map[int]bool
	graceAt map[int]int
	natural []float32 // width of each onset, in staff spaces
	lead    float32   // inline extras when not starting a system
}

type layout struct {
	sh     *score.Sheet
	o      Options
	sp     float32
	parts  []int
	staves []staffRef
	info   []measureInfo
	e      *Engraving
	// Ties and slurs waiting for their end.
	ties   map[[3]int]pending
	slurs  map[[3]int]pending
	wedges map[staffRef]pending
	ottava map[staffRef]pending
	tuplet map[[3]int]pending
	sys    int
	sysX0  float32
	sysX1  float32
	staffY map[staffRef]float32
}

type pending struct {
	x, y  float32
	above bool
	sys   int
	kind  string
}

func Layout(sh *score.Sheet, o Options) *Engraving {
	if o.Space <= 0 {
		o.Space = 8
	}
	l := &layout{sh: sh, o: o, sp: o.Space, e: &Engraving{Width: o.Width, Space: o.Space},
		ties: map[[3]int]pending{}, slurs: map[[3]int]pending{}, wedges: map[staffRef]pending{},
		ottava: map[staffRef]pending{}, tuplet: map[[3]int]pending{}}
	if len(sh.Parts) == 0 || len(sh.Parts[0].Measures) == 0 {
		return l.e
	}
	l.parts = []int{0}
	if o.ShowTeacher {
		for p := 1; p < len(sh.Parts); p++ {
			l.parts = append(l.parts, p)
		}
	}
	for _, p := range l.parts {
		for s := 1; s <= max(1, sh.Parts[p].Staves); s++ {
			l.staves = append(l.staves, staffRef{p, s})
		}
	}
	l.measureInfo()
	l.lines()
	return l.e
}

func (l *layout) measures(i int) []*score.Measure {
	var out []*score.Measure
	for _, p := range l.parts {
		if ms := l.sh.Parts[p].Measures; i < len(ms) {
			out = append(out, ms[i])
		} else {
			out = append(out, nil)
		}
	}
	return out
}

func (l *layout) measureInfo() {
	n := len(l.sh.Parts[0].Measures)
	clef := map[staffRef]clefInfo{}
	for _, r := range l.staves {
		c := clefInfo{"G", 2, 2}
		if r.staff >= 2 {
			c = clefInfo{"F", 4, -10}
		}
		clef[r] = c
	}
	fifths := map[int]int{}
	time := score.TimeSignature{Beats: 4, BeatType: 4}
	for i := range n {
		mi := measureInfo{clefs: map[staffRef]clefInfo{}, changed: map[staffRef]bool{}, fifths: map[int]int{},
			accAt: map[int]bool{}, graceAt: map[int]int{}}
		ms := l.measures(i)
		for pi, m := range ms {
			if m == nil {
				continue
			}
			p := l.parts[pi]
			if m.Fifths != nil && *m.Fifths != fifths[p] {
				fifths[p] = *m.Fifths
				mi.keyNew = mi.keyNew || i > 0
			}
			for s, c := range m.Clefs {
				r := staffRef{p, s}
				nc := clefOf(c)
				if nc != clef[r] && i > 0 {
					mi.changed[r] = true
				}
				clef[r] = nc
			}
			if pi == 0 && m.Time != nil {
				mi.timeNew = i > 0 && *m.Time != time
				time = *m.Time
			}
		}
		for _, r := range l.staves {
			mi.clefs[r] = clef[r]
		}
		for _, p := range l.parts {
			mi.fifths[p] = fifths[p]
		}
		mi.time = time
		// Clefs changed mid-measure carry into the next measure.
		for pi, m := range ms {
			if m == nil {
				continue
			}
			for _, cc := range m.ClefChanges {
				clef[staffRef{l.parts[pi], cc.Staff}] = clefOf(cc.Clef)
			}
		}
		set := map[int]bool{}
		length := 0.0
		for _, m := range ms {
			if m == nil {
				continue
			}
			length = max(length, m.Length)
			for _, nt := range m.Notes {
				t := Tick(nt.Offset)
				if nt.Grace {
					mi.graceAt[t]++
					continue
				}
				set[t] = true
				if nt.Accidental != "" {
					mi.accAt[t] = true
				}
			}
		}
		end := Tick(length)
		for t := range set {
			if t < end {
				mi.onsets = append(mi.onsets, t)
			}
		}
		if len(mi.onsets) == 0 {
			mi.onsets = []int{0}
		}
		sort.Ints(mi.onsets)
		end = max(end, mi.onsets[len(mi.onsets)-1]+TicksPerWhole/4)
		for k, t := range mi.onsets {
			next := end
			if k+1 < len(mi.onsets) {
				next = mi.onsets[k+1]
			}
			d := max(float64(next-t)/TicksPerWhole, 1.0/32)
			w := float32(1.4 + 2.5*math.Sqrt(d*4))
			if mi.accAt[t] {
				w += 1.1
			}
			w += float32(mi.graceAt[t]) * 1.3
			mi.natural = append(mi.natural, w)
		}
		mi.onsets = append(mi.onsets, end)
		if mi.keyNew {
			mi.lead += float32(abs(fifths[l.parts[0]]))*1.0 + 1.5
		}
		if mi.timeNew {
			mi.lead += 2.6
		}
		for range mi.changed {
			mi.lead += 2.2
			break
		}
		l.info = append(l.info, mi)
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (l *layout) header(i int) float32 {
	mi := l.info[i]
	w := float32(0.8 + wFClef + 1.0)
	maxF := 0
	for _, f := range mi.fifths {
		maxF = max(maxF, abs(f))
	}
	w += float32(maxF) * 1.0
	if maxF > 0 {
		w += 0.6
	}
	if i == 0 || mi.timeNew || l.sh.Parts[0].Measures[i].Time != nil && i == 0 {
		w += 2.6
	}
	return w
}

func (l *layout) left() float32 {
	w := float32(1.5)
	for _, p := range l.parts {
		if l.sh.Parts[p].Staves >= 2 {
			w += 1.6
			break
		}
	}
	return w * l.sp
}

func (l *layout) lines() {
	sp := l.sp
	avail := l.o.Width - l.left() - 1.5*sp
	var systems [][]int
	var cur []int
	used := float32(0)
	for i, mi := range l.info {
		w := float32(1.2) + sum(mi.natural)
		if len(cur) == 0 {
			w += l.header(i)
		} else {
			w += mi.lead
		}
		w *= sp
		if len(cur) > 0 && used+w > avail {
			systems = append(systems, cur)
			cur, used = nil, 0
			w = (float32(1.2) + sum(mi.natural) + l.header(i)) * sp
		}
		cur = append(cur, i)
		used += w
	}
	if len(cur) > 0 {
		systems = append(systems, cur)
	}
	y := 2 * sp
	if l.o.Title && l.sh.Title != "" {
		l.e.Items = append(l.e.Items, Item{Kind: KText, Text: l.sh.Title, Size: 2.4 * sp, X: l.o.Width / 2, Y: y + 2.2*sp})
		y += 5 * sp
	}
	for si, ms := range systems {
		l.sys = si
		y = l.system(ms, y, si == len(systems)-1, avail) + 3*sp
	}
	l.e.Height = y
}

func sum(xs []float32) float32 {
	s := float32(0)
	for _, x := range xs {
		s += x
	}
	return s
}

// extents are how far a staff's content reaches above its top line and
// below its bottom line, in staff spaces.
func (l *layout) extents(ms []int, r staffRef) (above, below float32) {
	above, below = 2.5, 2.5
	for _, i := range ms {
		pm := l.sh.Parts[r.part].Measures
		if i >= len(pm) {
			continue
		}
		c := l.info[i].clefs[r]
		notes := float32(0)
		for _, n := range pm[i].Notes {
			if n.Staff != r.staff && !(n.Staff == 0 && r.staff == 1) || n.Rest {
				continue
			}
			s := n.StaffStep()
			top := c.bottom + 8
			notes = max(notes, float32(s-top)/2+3.8)
			below = max(below, float32(c.bottom-s)/2+3.8)
		}
		above = max(above, notes)
		for _, d := range pm[i].Directions {
			if d.Staff == r.staff && d.Words != "" && d.Placement != "below" {
				// Words go above the notes and their stems (see directions).
				above = max(above, 4, notes+1.6)
			}
		}
		for _, b := range []score.Barline{pm[i].Left, pm[i].Right} {
			if b.Ending != "" && r == l.staves[0] {
				above = max(above, 5)
			}
		}
	}
	return
}

func (l *layout) system(ms []int, top float32, last bool, avail float32) float32 {
	sp := l.sp
	// Horizontal.
	fixed, flex := float32(0), float32(0)
	for k, i := range ms {
		fixed += 1.2
		if k == 0 {
			fixed += l.header(i)
		} else {
			fixed += l.info[i].lead
		}
		flex += sum(l.info[i].natural)
	}
	scale := (avail/sp - fixed) / flex
	if last && scale > 1.4 {
		scale = 1
	}
	scale = max(scale, 0.6)
	x0 := l.left()
	l.sysX0 = x0
	x := x0
	sys := System{}
	for k, i := range ms {
		mi := l.info[i]
		box := MeasureBox{Index: i, X0: x}
		if k == 0 {
			x += l.header(i) * sp
		} else {
			x += mi.lead * sp
		}
		x += 1.0 * sp
		for j, t := range mi.onsets[:len(mi.onsets)-1] {
			ox := x
			if mi.accAt[t] {
				ox += 1.1 * sp
			}
			ox += float32(mi.graceAt[t]) * 1.3 * sp
			box.Onsets = append(box.Onsets, Onset{Tick: t, X: ox})
			x += mi.natural[j] * scale * sp
		}
		x += 0.2 * sp
		box.X1 = x
		if k > 0 || true {
			box.X0 = max(box.X0, box.X0)
		}
		sys.Measures = append(sys.Measures, box)
	}
	l.sysX1 = x
	// Vertical.
	l.staffY = map[staffRef]float32{}
	y := top
	prevBelow := float32(0)
	for k, r := range l.staves {
		above, below := l.extents(ms, r)
		if k == 0 {
			y += above * sp
		} else {
			gap := prevBelow + above
			if r.part != l.staves[k-1].part {
				gap += 1.5
			}
			y += (4 + max(gap, 5)) * sp
		}
		l.staffY[r] = y
		prevBelow = below
	}
	sys.Top = l.staffY[l.staves[0]]
	sys.Bottom = y + 4*sp
	l.drawSystem(ms, &sys)
	l.e.Systems = append(l.e.Systems, sys)
	return sys.Bottom + prevBelow*sp
}

func (l *layout) glyph(r rune, x, y float32, scale float32) {
	l.e.Items = append(l.e.Items, Item{Kind: KGlyph, R: r, X: x, Y: y, Size: 4 * l.sp * scale})
}

func (l *layout) noteGlyph(r rune, x, y, scale float32, k NoteKey) {
	l.e.Items = append(l.e.Items, Item{Kind: KGlyph, R: r, X: x, Y: y, Size: 4 * l.sp * scale, Note: k, HasNote: true})
}

func (l *layout) line(x1, y1, x2, y2, w float32) {
	l.e.Items = append(l.e.Items, Item{Kind: KLine, X: x1, Y: y1, X2: x2, Y2: y2, W: w})
}

func (l *layout) text(s string, x, y, size float32, italic bool) {
	l.e.Items = append(l.e.Items, Item{Kind: KText, Text: s, X: x, Y: y, Size: size, Italic: italic})
}

func (l *layout) staffLines(r staffRef, x0, x1 float32) {
	y := l.staffY[r]
	for i := range 5 {
		l.line(x0, y+float32(i)*l.sp, x1, y+float32(i)*l.sp, 0.13*l.sp)
	}
}

func (l *layout) yOf(r staffRef, c clefInfo, step int) float32 {
	return l.staffY[r] + float32(c.bottom+8-step)*l.sp/2
}

func (l *layout) clefGlyph(c clefInfo, r staffRef, x float32, small bool) float32 {
	y := l.staffY[r] + float32(5-c.line)*l.sp
	g, w := rune(gClef), float32(wGClef)
	switch c.sign {
	case "F":
		g, w = fClef, wFClef
	case "C":
		g, w = cClef, 2.8
	}
	scale := float32(1)
	if small {
		scale = 0.75
		switch g {
		case gClef:
			g = gClefChange
		case fClef:
			g = fClefChange
		}
	}
	l.glyph(g, x, y, 1)
	if small {
		l.e.Items[len(l.e.Items)-1].Size *= scale
	}
	return w * scale * l.sp
}

func (l *layout) keySig(fifths int, c clefInfo, r staffRef, x float32) float32 {
	if fifths == 0 {
		return 0
	}
	steps := music.SignatureSteps(fifths, music.Treble)
	shift := c.bottom - 2
	if c.sign == "F" {
		steps = music.SignatureSteps(fifths, music.Bass)
		shift = c.bottom + 10
	}
	g := rune(accSharp)
	if fifths < 0 {
		g = accFlat
	}
	for i, s := range steps {
		l.glyph(g, x+float32(i)*l.sp, l.yOf(r, c, s+shift), 1)
	}
	return float32(len(steps))*l.sp + 0.6*l.sp
}

func (l *layout) timeSig(t score.TimeSignature, r staffRef, x float32) float32 {
	y := l.staffY[r]
	digits := func(n int, yy float32) float32 {
		s := strconv.Itoa(n)
		w := float32(len(s)) * wDigit * l.sp
		for i, ch := range s {
			l.glyph(timeSig0+ch-'0', x+float32(i)*wDigit*l.sp, yy, 1)
		}
		return w
	}
	w1 := digits(t.Beats, y+1*l.sp)
	w2 := digits(t.BeatType, y+3*l.sp)
	return max(w1, w2) + 0.8*l.sp
}

func (l *layout) drawSystem(ms []int, sys *System) {
	sp := l.sp
	x0, x1 := l.sysX0, l.sysX1
	for _, r := range l.staves {
		l.staffLines(r, x0, x1)
	}
	// The system's left line, braces, measure number.
	first, lastStaff := l.staves[0], l.staves[len(l.staves)-1]
	l.line(x0, l.staffY[first], x0, l.staffY[lastStaff]+4*sp, 0.16*sp)
	for _, p := range l.parts {
		if l.sh.Parts[p].Staves >= 2 {
			a, b := l.staffY[staffRef{p, 1}], l.staffY[staffRef{p, l.sh.Parts[p].Staves}]+4*sp
			l.e.Items = append(l.e.Items, Item{Kind: KGlyph, R: brace, X: x0 - 1.3*sp, Y: b, Size: b - a})
		}
	}
	if num := l.sh.Parts[0].Measures[ms[0]].Number; num != "" && ms[0] > 0 {
		l.text(num, x0, l.staffY[first]-1.2*sp, 1.2*sp, true)
	}
	// Header.
	mi := l.info[ms[0]]
	for _, r := range l.staves {
		x := x0 + 0.8*sp
		c := mi.clefs[r]
		x += l.clefGlyph(c, r, x, false) + 1.0*sp
		f := mi.fifths[r.part]
		x += l.keySig(f, c, r, x)
		if ms[0] == 0 || mi.timeNew {
			l.timeSig(mi.time, r, x)
		}
	}
	for k, i := range ms {
		box := sys.Measures[k]
		l.drawMeasure(i, box, k == 0, k == len(ms)-1)
	}
	// Close what continues on the next system.
	l.closeAtSystemEnd()
}

func (l *layout) closeAtSystemEnd() {
	for k, p := range l.slurs {
		if p.sys == l.sys {
			l.curve(p.x, p.y, l.sysX1-0.5*l.sp, p.y, p.above, false)
			p.sys = -1
			l.slurs[k] = p
		}
	}
	for k, p := range l.ties {
		if p.sys == l.sys {
			l.curve(p.x, p.y, l.sysX1-0.3*l.sp, p.y, p.above, true)
			p.sys = -1
			l.ties[k] = p
		}
	}
	for r, p := range l.wedges {
		if p.sys == l.sys {
			l.hairpin(p, l.sysX1-l.sp, r)
			p.sys, p.x = -1, l.sysX0+l.header(0)*l.sp
			l.wedges[r] = p
		}
	}
	for r, p := range l.ottava {
		if p.sys == l.sys {
			y := l.staffY[r] - 3*l.sp
			l.e.Items = append(l.e.Items, Item{Kind: KLine, X: p.x, Y: y, X2: l.sysX1, Y2: y, W: 0.12 * l.sp, Dashed: true})
			p.sys = -1
			l.ottava[r] = p
		}
	}
}

// curve is a slur or tie from (x1,y1) to (x2,y2), arched up when above.
func (l *layout) curve(x1, y1, x2, y2 float32, above, tie bool) {
	sp := l.sp
	if x2-x1 < 0.5*sp {
		x2 = x1 + 0.5*sp
	}
	dx := x2 - x1
	h := min(max(0.18*dx, 0.6*sp), 2.2*sp)
	if tie {
		h = min(max(0.12*dx, 0.4*sp), 1.2*sp)
	}
	dir := float32(1)
	if above {
		dir = -1
	}
	th := 0.16 * sp
	c1x, c2x := x1+dx*0.25, x2-dx*0.25
	ops := []Op{
		{C: 'M', P: [6]float32{x1, y1}},
		{C: 'C', P: [6]float32{c1x, y1 + dir*h, c2x, y2 + dir*h, x2, y2}},
		{C: 'C', P: [6]float32{c2x, y2 + dir*(h-th), c1x, y1 + dir*(h-th), x1, y1}},
		{C: 'Z'},
	}
	l.e.Items = append(l.e.Items, Item{Kind: KShape, Ops: ops})
}

func (l *layout) hairpin(p pending, x2 float32, r staffRef) {
	sp := l.sp
	y := p.y
	open := 0.6 * sp
	if p.kind == "crescendo" {
		l.line(p.x, y, x2, y-open, 0.1*sp)
		l.line(p.x, y, x2, y+open, 0.1*sp)
	} else {
		l.line(p.x, y-open, x2, y, 0.1*sp)
		l.line(p.x, y+open, x2, y, 0.1*sp)
	}
}

type chord struct {
	notes []*score.Note
	tick  int
	x     float32
	r     staffRef
	clef  clefInfo
	up    bool
	stemX float32
	stemY float32 // end of the stem, away from the heads
	headY []float32
	beam  []score.Beam
	grace bool
	voice string
	rest  bool
	key   []NoteKey
}

func noteType(n *score.Note) string {
	if n.Type != "" {
		return n.Type
	}
	switch d := n.Length; {
	case d >= 1:
		return "whole"
	case d >= 0.5:
		return "half"
	case d >= 0.25:
		return "quarter"
	case d >= 0.125:
		return "eighth"
	case d >= 1.0/16:
		return "16th"
	}
	return "32nd"
}

func flags(t string) int {
	switch t {
	case "eighth":
		return 1
	case "16th":
		return 2
	case "32nd":
		return 3
	case "64th":
		return 4
	}
	return 0
}

func (l *layout) onsetX(box MeasureBox, t int) float32 {
	x := box.Onsets[0].X
	for _, o := range box.Onsets {
		if o.Tick <= t {
			x = o.X
		}
	}
	return x
}

func (l *layout) drawMeasure(i int, box MeasureBox, sysStart, sysEnd bool) {
	sp := l.sp
	mi := l.info[i]
	ms := l.measures(i)
	// Inline clef, key and time changes.
	if !sysStart {
		x := box.X0 + 0.6*sp
		changedAny := false
		for r := range mi.changed {
			l.clefGlyph(mi.clefs[r], r, x, true)
			changedAny = true
		}
		if changedAny {
			x += 2.2 * sp
		}
		if mi.keyNew {
			for _, r := range l.staves {
				l.keySig(mi.fifths[r.part], mi.clefs[r], r, x)
			}
			x += float32(abs(mi.fifths[l.parts[0]]))*sp + 1.5*sp
		}
		if mi.timeNew {
			for _, r := range l.staves {
				l.timeSig(mi.time, r, x)
			}
		}
	}
	for pi, m := range ms {
		if m == nil {
			continue
		}
		p := l.parts[pi]
		l.drawPartMeasure(i, p, m, box, sysStart)
		l.barlines(i, p, m, box, sysStart)
	}
	l.volta(ms[0], box)
}

func (l *layout) partSpan(p int) (float32, float32) {
	n := max(1, l.sh.Parts[p].Staves)
	return l.staffY[staffRef{p, 1}], l.staffY[staffRef{p, n}] + 4*l.sp
}

func (l *layout) barlines(i, p int, m *score.Measure, box MeasureBox, sysStart bool) {
	sp := l.sp
	a, b := l.partSpan(p)
	dots := func(x float32) {
		n := max(1, l.sh.Parts[p].Staves)
		for s := 1; s <= n; s++ {
			y := l.staffY[staffRef{p, s}]
			l.glyph(repeatDot, x, y+1.5*sp, 1)
			l.glyph(repeatDot, x, y+2.5*sp, 1)
		}
	}
	x := box.X1
	switch {
	case m.Right.Repeat == "backward":
		l.line(x-0.25*sp, a, x-0.25*sp, b, 0.5*sp)
		l.line(x-0.9*sp, a, x-0.9*sp, b, 0.16*sp)
		dots(x - 1.7*sp)
	case m.Right.Style == "light-heavy" || i == len(l.sh.Parts[0].Measures)-1:
		l.line(x-0.25*sp, a, x-0.25*sp, b, 0.5*sp)
		l.line(x-0.9*sp, a, x-0.9*sp, b, 0.16*sp)
	case m.Right.Style == "light-light":
		l.line(x, a, x, b, 0.16*sp)
		l.line(x-0.5*sp, a, x-0.5*sp, b, 0.16*sp)
	default:
		l.line(x, a, x, b, 0.16*sp)
	}
	if m.Left.Repeat == "forward" {
		lx := box.X0
		if sysStart {
			lx = box.Onsets[0].X - 2.2*sp
		}
		l.line(lx+0.25*sp, a, lx+0.25*sp, b, 0.5*sp)
		l.line(lx+0.9*sp, a, lx+0.9*sp, b, 0.16*sp)
		dots(lx + 1.3*sp)
	}
}

func (l *layout) volta(m *score.Measure, box MeasureBox) {
	if m == nil {
		return
	}
	sp := l.sp
	y := l.staffY[l.staves[0]] - 3.5*sp
	for _, b := range []score.Barline{m.Left, m.Right} {
		if b.Ending == "" {
			continue
		}
		switch b.EndType {
		case "start":
			l.line(box.X0+0.3*sp, y, box.X1-0.3*sp, y, 0.12*sp)
			l.line(box.X0+0.3*sp, y, box.X0+0.3*sp, y+1.6*sp, 0.12*sp)
			l.text(b.Ending+".", box.X0+0.7*sp, y+1.3*sp, 1.3*sp, false)
		case "stop":
			l.line(box.X0, y, box.X1-0.3*sp, y, 0.12*sp)
			l.line(box.X1-0.3*sp, y, box.X1-0.3*sp, y+1.6*sp, 0.12*sp)
		case "discontinue":
			l.line(box.X0, y, box.X1-0.3*sp, y, 0.12*sp)
		}
	}
	// A middle measure of a multi-measure ending carries the bracket.
	if m.Left.Ending == "" && m.Right.Ending == "" {
		return
	}
}

func (l *layout) drawPartMeasure(i, p int, m *score.Measure, box MeasureBox, sysStart bool) {
	sp := l.sp
	// Voices per staff, to set stems apart.
	voices := map[int]map[string]bool{}
	for _, n := range m.Notes {
		s := max(n.Staff, 1)
		if voices[s] == nil {
			voices[s] = map[string]bool{}
		}
		voices[s][n.Voice] = true
	}
	clefAt := func(s int, off float64) clefInfo {
		c := l.info[i].clefs[staffRef{p, s}]
		for _, cc := range m.ClefChanges {
			if cc.Staff == s && cc.Offset <= off+1e-9 {
				c = clefOf(cc.Clef)
			}
		}
		return c
	}
	for _, cc := range m.ClefChanges {
		if cc.Offset <= 0 {
			continue
		}
		r := staffRef{p, cc.Staff}
		l.clefGlyph(clefOf(cc.Clef), r, l.onsetX(box, Tick(cc.Offset))-2.3*sp, true)
	}
	// Build chords in order.
	var chords []*chord
	var last *chord
	graceIdx := map[int]int{}
	for _, n := range m.Notes {
		s := max(n.Staff, 1)
		r := staffRef{p, s}
		if n.Chord && last != nil && last.r == r {
			last.notes = append(last.notes, n)
			continue
		}
		t := Tick(n.Offset)
		c := &chord{notes: []*score.Note{n}, tick: t, r: r, clef: clefAt(s, n.Offset), beam: n.Beams, grace: n.Grace, voice: n.Voice, rest: n.Rest}
		c.x = l.onsetX(box, t)
		if n.Grace {
			graceIdx[t]++
		}
		chords = append(chords, c)
		last = c
	}
	// Grace notes sit before their main note, nearest last.
	for k := len(chords) - 1; k >= 0; k-- {
		c := chords[k]
		if !c.grace {
			continue
		}
		n := graceIdx[c.tick]
		graceIdx[c.tick]--
		c.x -= float32(graceIdx[c.tick]+1) * 1.3 * sp
		_ = n
	}
	for _, c := range chords {
		slices.SortFunc(c.notes, func(a, b *score.Note) int { return a.StaffStep() - b.StaffStep() })
		if c.rest {
			l.rest(c, m, box, len(voices[c.r.staff]) > 1)
			continue
		}
		multi := len(voices[c.r.staff]) > 1
		c.up = l.stemUp(c, multi)
		l.heads(i, c)
	}
	l.autoBeam(chords, l.info[i].time)
	l.beamsAndStems(chords)
	for _, c := range chords {
		if c.rest {
			continue
		}
		l.marks(i, p, c)
	}
	l.directions(p, m, box, chords)
}

func (l *layout) stemUp(c *chord, multi bool) bool {
	n := c.notes[0]
	if n.Stem == "up" {
		return true
	}
	if n.Stem == "down" {
		return false
	}
	if multi {
		return c.voice == "1" || c.voice == "5" || c.voice == ""
	}
	mid := c.clef.bottom + 4
	lo, hi := c.notes[0].StaffStep(), c.notes[len(c.notes)-1].StaffStep()
	return (hi-mid)+(lo-mid) < 0
}

func (l *layout) rest(c *chord, m *score.Measure, box MeasureBox, multi bool) {
	sp := l.sp
	n := c.notes[0]
	top := l.staffY[c.r]
	y := top + 2*sp
	t := noteType(n)
	g := rune(restQuarter)
	switch t {
	case "whole":
		g, y = restWhole, top+sp
	case "half":
		g = restHalf
	case "quarter":
	case "eighth":
		g = rest8th
	case "16th":
		g = rest8th + 1
	case "32nd":
		g = rest8th + 2
	}
	x := c.x
	if n.MeasureRest || n.Length >= m.Length-1e-9 && len(box.Onsets) == 1 {
		g, y = restWhole, top+sp
		x = (box.Onsets[0].X+box.X1)/2 - 0.6*sp
	}
	if n.HasDisplay {
		y = l.yOf(c.r, c.clef, n.DisplayStep)
		if g == restWhole {
			y -= sp
		}
	} else if multi {
		if c.voice == "1" || c.voice == "5" {
			y -= 2 * sp
		} else {
			y += 2 * sp
		}
	}
	if c.grace || n.Hidden {
		return
	}
	l.glyph(g, x, y, 1)
	for d := range n.Dots {
		l.glyph(augDot, x+1.6*sp+float32(d)*0.5*sp, top+1.5*sp, 1)
	}
}

func (l *layout) headWidth(t string) float32 {
	if t == "whole" {
		return wWhole * l.sp
	}
	return wBlack * l.sp
}

func (l *layout) heads(measure int, c *chord) {
	sp := l.sp
	scale := float32(1)
	if c.grace {
		scale = 0.6
	}
	t := noteType(c.notes[0])
	g := rune(noteheadBlack)
	switch t {
	case "whole", "breve":
		g = noteheadWhole
	case "half":
		g = noteheadHalf
	}
	hw := l.headWidth(t) * scale
	top := l.staffY[c.r]
	bottomStep, topStep := c.clef.bottom, c.clef.bottom+8
	// Seconds sit on the other side of the stem.
	offs := make([]float32, len(c.notes))
	for k := 1; k < len(c.notes); k++ {
		if c.notes[k].StaffStep()-c.notes[k-1].StaffStep() == 1 && offs[k-1] == 0 {
			if c.up {
				offs[k] = hw - 0.1*sp
			} else {
				offs[k-1] = -(hw - 0.1*sp)
			}
		}
	}
	accCol := float32(0)
	lastAcc := 1000
	for k := len(c.notes) - 1; k >= 0; k-- {
		n := c.notes[k]
		s := n.StaffStep()
		y := l.yOf(c.r, c.clef, s)
		key := NoteKey{measure, c.tick, n.Midi}
		c.key = append(c.key, key)
		c.headY = append(c.headY, y)
		x := c.x + offs[k]
		l.noteGlyph(g, x, y, scale, key)
		// Ledger lines.
		for ls := topStep + 2; ls <= s; ls += 2 {
			ly := l.yOf(c.r, c.clef, ls)
			l.line(c.x-0.4*sp*scale+min(0, offs[k]), ly, c.x+hw+0.4*sp*scale+max(0, offs[k]), ly, 0.16*sp)
		}
		for ls := bottomStep - 2; ls >= s; ls -= 2 {
			ly := l.yOf(c.r, c.clef, ls)
			l.line(c.x-0.4*sp*scale+min(0, offs[k]), ly, c.x+hw+0.4*sp*scale+max(0, offs[k]), ly, 0.16*sp)
		}
		if a := n.Accidental; a != "" {
			r, w := accRune(a)
			if lastAcc-s < 6 {
				accCol += w + 0.2
			} else {
				accCol = w
			}
			lastAcc = s
			ax := c.x + min(0, offs[0]) - (accCol+0.25)*sp*scale
			l.noteGlyph(r, ax, y, scale, key)
		}
		for d := range n.Dots {
			dy := y
			if (s-bottomStep)%2 == 0 {
				dy -= sp / 2
			}
			dx := c.x + hw + max(0, offs[k]) + 0.35*sp + float32(d)*0.5*sp
			l.noteGlyph(augDot, dx, dy, scale, key)
		}
	}
	_ = top
}

func accRune(a string) (rune, float32) {
	switch a {
	case "sharp":
		return accSharp, wSharp
	case "flat":
		return accFlat, wFlat
	case "natural":
		return accNatural, wNatural
	case "double-sharp", "sharp-sharp":
		return accDoubleSharp, 1.0
	case "flat-flat":
		return accDoubleFlat, 1.6
	}
	return accNatural, wNatural
}

func (l *layout) stemBase(c *chord) (x, near, far float32) {
	sp := l.sp
	scale := float32(1)
	if c.grace {
		scale = 0.6
	}
	hw := l.headWidth(noteType(c.notes[0])) * scale
	lo, hi := c.headY[0], c.headY[0]
	for _, y := range c.headY {
		lo, hi = max(lo, y), min(hi, y)
	}
	if c.up {
		return c.x + hw - 0.06*sp, lo, hi
	}
	return c.x + 0.06*sp, hi, lo
}

func (l *layout) beamsAndStems(chords []*chord) {
	sp := l.sp
	// Natural stem ends.
	for _, c := range chords {
		if c.rest {
			continue
		}
		x, _, far := l.stemBase(c)
		if noteType(c.notes[0]) == "whole" {
			c.stemY = far // no stem; fingering and other marks still clear it
			continue
		}
		length := 3.5 * sp
		if c.grace {
			length = 2.2 * sp
		}
		c.stemX = x
		mid := l.staffY[c.r] + 2*sp
		if c.up {
			c.stemY = min(far-length, max(far-length, mid))
			if far-length > mid && !c.grace {
				c.stemY = mid
			}
		} else {
			c.stemY = max(far+length, min(far+length, mid))
			if far+length < mid && !c.grace {
				c.stemY = mid
			}
		}
	}
	// Beam groups by staff and voice.
	type gkey struct {
		r     staffRef
		voice string
		grace bool
	}
	open := map[gkey][]*chord{}
	var groups [][]*chord
	for _, c := range chords {
		if c.rest && len(c.beam) == 0 {
			continue
		}
		var b1 string
		for _, b := range c.beam {
			if b.Number == 1 {
				b1 = b.Value
			}
		}
		k := gkey{c.r, c.voice, c.grace}
		switch b1 {
		case "begin":
			open[k] = []*chord{c}
		case "continue":
			if open[k] != nil {
				open[k] = append(open[k], c)
			}
		case "end":
			if g := open[k]; g != nil {
				groups = append(groups, append(g, c))
				delete(open, k)
			}
		}
	}
	beamed := map[*chord]bool{}
	for _, g := range groups {
		var notes []*chord
		for _, c := range g {
			if !c.rest {
				notes = append(notes, c)
			}
		}
		if len(notes) < 2 {
			continue
		}
		// One stem direction for the group.
		up := 0
		explicit := false
		for _, c := range notes {
			if c.notes[0].Stem != "" {
				explicit = true
			}
			if c.up {
				up++
			} else {
				up--
			}
		}
		dir := up >= 0
		if explicit {
			dir = notes[0].up
		}
		for _, c := range notes {
			if c.up != dir {
				c.up = dir
				x, _, far := l.stemBase(c)
				c.stemX = x
				if dir {
					c.stemY = far - 3.5*sp
				} else {
					c.stemY = far + 3.5*sp
				}
			}
		}
		a, b := notes[0], notes[len(notes)-1]
		slope := float32(0)
		if b.stemX > a.stemX {
			dy := max(-sp, min(sp, b.stemY-a.stemY))
			slope = dy / (b.stemX - a.stemX)
		}
		at := func(x float32) float32 { return a.stemY + slope*(x-a.stemX) }
		// Shift the beam so every stem keeps a minimum length.
		shift := float32(0)
		minLen := 2.6 * sp
		if a.grace {
			minLen = 1.8 * sp
		}
		for _, c := range notes {
			_, _, far := l.stemBase(c)
			y := at(c.stemX)
			if dir {
				shift = min(shift, (far-minLen)-y)
			} else {
				shift = max(shift, (far+minLen)-y)
			}
		}
		for _, c := range notes {
			c.stemY = at(c.stemX) + shift
			beamed[c] = true
		}
		th := 0.5 * sp
		if a.grace {
			th = 0.3 * sp
		}
		gap := 0.75 * sp
		toward := float32(1)
		if !dir {
			toward = -1
		}
		beamRect := func(x1, x2 float32, level int) {
			y1 := at(x1) + shift + toward*float32(level)*gap
			y2 := at(x2) + shift + toward*float32(level)*gap
			off := toward * th
			l.e.Items = append(l.e.Items, Item{Kind: KShape, Ops: []Op{
				{C: 'M', P: [6]float32{x1, y1}}, {C: 'L', P: [6]float32{x2, y2}},
				{C: 'L', P: [6]float32{x2, y2 + off}}, {C: 'L', P: [6]float32{x1, y1 + off}}, {C: 'Z'},
			}})
		}
		beamRect(a.stemX-0.06*sp, b.stemX+0.06*sp, 0)
		// Secondary beams.
		for level := 2; level <= 4; level++ {
			var start *chord
			for k, c := range notes {
				v := ""
				for _, bm := range c.beam {
					if bm.Number == level {
						v = bm.Value
					}
				}
				switch v {
				case "begin":
					start = c
				case "end":
					if start != nil {
						beamRect(start.stemX-0.06*sp, c.stemX+0.06*sp, level-1)
						start = nil
					}
				case "forward hook":
					beamRect(c.stemX, c.stemX+1.1*sp, level-1)
				case "backward hook":
					beamRect(c.stemX-1.1*sp, c.stemX, level-1)
				}
				_ = k
			}
		}
	}
	for _, c := range chords {
		if c.rest || noteType(c.notes[0]) == "whole" {
			continue
		}
		_, near, _ := l.stemBase(c)
		w := 0.12 * sp
		l.line(c.stemX, near, c.stemX, c.stemY, w)
		if f := flags(noteType(c.notes[0])); f > 0 && !beamed[c] {
			g := rune(flag8thUp + 2*(f-1))
			if !c.up {
				g = flag8thDown + rune(2*(f-1))
			}
			scale := float32(1)
			if c.grace {
				scale = 0.6
			}
			l.glyph(g, c.stemX-0.06*sp, c.stemY, scale)
		}
	}
}

func (l *layout) marks(measure, p int, c *chord) {
	sp := l.sp
	top := l.staffY[c.r]
	hiY, loY := c.headY[0], c.headY[0]
	for _, y := range c.headY {
		hiY, loY = min(hiY, y), max(loY, y)
	}
	hw := l.headWidth(noteType(c.notes[0]))
	cx := c.x + hw/2
	n0 := c.notes[0]
	// Articulations on the head side, away from the stem.
	artY := loY + 1.2*sp
	above := false
	if !c.up {
		artY, above = hiY-1.2*sp, true
	}
	for _, n := range c.notes {
		if n.Staccato {
			r := rune(staccatoBelow)
			if above {
				r = staccatoAbove
			}
			l.glyph(r, cx-0.14*sp, artY, 1)
			break
		}
	}
	for _, n := range c.notes {
		if n.Accent {
			r, dy := rune(accentBelow), float32(0.8)*sp
			if above {
				r, dy = accentAbove, -0.8*sp
			}
			l.glyph(r, cx-0.6*sp, artY+dy, 1)
			break
		}
		if n.Tenuto {
			r := rune(tenutoBelow)
			if above {
				r = tenutoAbove
			}
			l.glyph(r, cx-0.6*sp, artY, 1)
			break
		}
	}
	for _, n := range c.notes {
		if n.Fermata {
			y := min(top-1.0*sp, hiY-1.6*sp)
			if c.up {
				y = min(y, c.stemY-0.8*sp)
			}
			l.glyph(fermataAbove, cx-1.1*sp, y, 1)
			break
		}
	}
	// Fingering: above the upper staff, below the lower.
	var fingers []string
	for _, n := range c.notes {
		if n.Finger != "" {
			fingers = append(fingers, n.Finger)
		}
	}
	if len(fingers) > 0 {
		below := c.r.staff >= 2
		if below {
			y := max(loY+2.0*sp, top+5.4*sp)
			if !c.up {
				y = max(y, c.stemY+1.8*sp)
			}
			for k := range fingers {
				// The top note's finger first, as in print.
				l.fingering(fingers[len(fingers)-1-k], cx, y+float32(k)*1.3*sp)
			}
		} else {
			y := min(hiY-1.2*sp, top-0.7*sp)
			if c.up {
				y = min(y, c.stemY-0.6*sp)
			}
			for k := range fingers {
				l.fingering(fingers[len(fingers)-1-k], cx, y-float32(k)*1.3*sp)
			}
		}
	}
	// Ties.
	for k, n := range c.notes {
		y := c.headY[len(c.notes)-1-k]
		key := [3]int{p, c.r.staff, n.Midi}
		tieAbove := !c.up
		if len(c.notes) > 1 {
			tieAbove = k >= (len(c.notes)+1)/2
		}
		dy := 0.6 * sp
		if tieAbove {
			dy = -0.6 * sp
		}
		if n.TieStop {
			if st, ok := l.ties[key]; ok {
				x1, y1 := st.x, st.y
				if st.sys != l.sys {
					x1, y1 = c.x-3*sp, y+dy
				}
				l.curve(x1, y1, c.x-0.15*sp, y+dy, st.above, true)
				delete(l.ties, key)
			}
		}
		if n.TieStart {
			l.ties[key] = pending{x: c.x + hw + 0.15*sp, y: y + dy, above: tieAbove, sys: l.sys}
		}
	}
	// Slurs.
	for _, n := range c.notes {
		for _, s := range n.Slurs {
			key := [3]int{p, c.r.staff, s.Number}
			switch s.Type {
			case "start":
				ab := !c.up
				if s.Placement == "above" {
					ab = true
				} else if s.Placement == "below" {
					ab = false
				}
				l.slurs[key] = pending{above: ab, sys: l.sys, x: cx, y: l.slurY(c, ab)}
			case "stop":
				st, ok := l.slurs[key]
				if !ok {
					continue
				}
				x1, y1 := st.x, st.y
				y2 := l.slurY(c, st.above)
				if st.sys != l.sys {
					x1, y1 = l.sysX0+l.header(0)*sp*0.8, y2
				}
				l.curve(x1, y1, cx, y2, st.above, false)
				delete(l.slurs, key)
			}
		}
	}
	// Tuplet numbers.
	if t := n0.Tuplet; t != nil {
		key := [3]int{p, c.r.staff, 0}
		if t.Start {
			l.tuplet[key] = pending{x: cx, y: c.stemY, above: c.up, sys: l.sys}
			if t.Actual > 0 {
				l.tuplet[key] = pending{x: cx, y: c.stemY, above: c.up, sys: l.sys, kind: strconv.Itoa(t.Actual)}
			}
		}
		if t.Stop {
			if st, ok := l.tuplet[key]; ok && st.sys == l.sys {
				x := (st.x + cx) / 2
				y := min(st.y, c.stemY) - 1.0*sp
				if !st.above {
					y = max(st.y, c.stemY) + 2.0*sp
				}
				num := st.kind
				if num == "" {
					num = "3"
				}
				for k, ch := range num {
					l.glyph(tuplet0+ch-'0', x-0.6*sp+float32(k)*1.2*sp, y, 1)
				}
				delete(l.tuplet, key)
			}
		}
	}
}

func (l *layout) slurY(c *chord, above bool) float32 {
	hiY, loY := c.headY[0], c.headY[0]
	for _, y := range c.headY {
		hiY, loY = min(hiY, y), max(loY, y)
	}
	if above {
		return hiY - 1.0*l.sp
	}
	return loY + 1.0*l.sp
}

func (l *layout) fingering(f string, cx, y float32) {
	sp := l.sp
	digits := []rune{}
	for _, r := range f {
		if r >= '0' && r <= '5' {
			digits = append(digits, r)
		}
	}
	if len(digits) == 0 {
		return
	}
	w := float32(len(digits)) * 0.75 * sp
	for k, r := range digits {
		l.e.Items = append(l.e.Items, Item{Kind: KGlyph, R: fingering0 + r - '0', X: cx - w/2 + float32(k)*0.75*sp, Y: y, Size: 4 * sp * 0.8})
	}
}

func (l *layout) directions(p int, m *score.Measure, box MeasureBox, chords []*chord) {
	sp := l.sp
	staves := max(1, l.sh.Parts[p].Staves)
	for _, d := range m.Directions {
		s := min(max(d.Staff, 1), staves)
		r := staffRef{p, s}
		top := l.staffY[r]
		x := l.onsetX(box, Tick(d.Offset))
		belowY := top + 4*sp + 3*sp
		if staves >= 2 && s == 1 {
			belowY = (top+4*sp+l.staffY[staffRef{p, 2}])/2 + 0.6*sp
		}
		aboveY := top - 2*sp
		if d.Dynamics != "" {
			y := belowY
			if d.Placement == "above" {
				y = aboveY
			}
			dx := x - 0.5*sp
			for _, ch := range d.Dynamics {
				if g, ok := dynamicRune(ch); ok {
					l.glyph(g, dx, y, 1)
					dx += 1.4 * sp
				}
			}
		}
		if d.Words != "" {
			y := aboveY
			if d.Placement == "below" {
				y = belowY
			} else {
				// Clear the staff's heads and upward stems.
				for _, c := range chords {
					if c.r != r || c.rest {
						continue
					}
					for _, h := range c.headY {
						y = min(y, h-1.6*sp)
					}
					if c.up {
						y = min(y, c.stemY-0.8*sp)
					}
				}
			}
			l.text(d.Words, x, y, 1.5*sp, true)
		}
		switch d.Wedge {
		case "crescendo", "diminuendo":
			y := belowY - 0.6*sp
			l.wedges[r] = pending{x: x, y: y, sys: l.sys, kind: d.Wedge}
		case "stop":
			if st, ok := l.wedges[r]; ok {
				l.hairpin(st, x, r)
				delete(l.wedges, r)
			}
		}
		if d.OctaveSet {
			y := top - 3*sp
			if d.Octave != 0 {
				g := rune(ottava)
				if d.Octave < 0 {
					g = ottavaBassaVb
					y = top + 7*sp
				}
				l.glyph(g, x, y, 1)
				l.ottava[r] = pending{x: x + 2.4*sp, y: y, sys: l.sys}
			} else if st, ok := l.ottava[r]; ok {
				x1 := st.x
				if st.sys != l.sys {
					x1 = l.sysX0 + l.header(0)*sp
				}
				l.e.Items = append(l.e.Items, Item{Kind: KLine, X: x1, Y: st.y, X2: box.X1 - sp, Y2: st.y, W: 0.12 * sp, Dashed: true})
				l.line(box.X1-sp, st.y, box.X1-sp, st.y+sp, 0.12*sp)
				delete(l.ottava, r)
			}
		}
	}
}

// autoBeam beams eighths and shorter within a beat, for voices whose score
// gives no beams.
func (l *layout) autoBeam(chords []*chord, t score.TimeSignature) {
	beat := TicksPerWhole / max(1, t.BeatType)
	if t.BeatType == 8 && t.Beats%3 == 0 {
		beat *= 3
	}
	type vkey struct {
		r     staffRef
		voice string
	}
	byVoice := map[vkey][]*chord{}
	var order []vkey
	for _, c := range chords {
		if c.grace {
			continue
		}
		k := vkey{c.r, c.voice}
		if _, ok := byVoice[k]; !ok {
			order = append(order, k)
		}
		byVoice[k] = append(byVoice[k], c)
	}
	for _, k := range order {
		cs := byVoice[k]
		beamed := false
		for _, c := range cs {
			if len(c.beam) > 0 {
				beamed = true
			}
		}
		if beamed {
			continue
		}
		var run []*chord
		flush := func() {
			if len(run) >= 2 {
				for j, c := range run {
					v := "continue"
					if j == 0 {
						v = "begin"
					} else if j == len(run)-1 {
						v = "end"
					}
					c.beam = []score.Beam{{Number: 1, Value: v}}
					if flags(noteType(c.notes[0])) >= 2 {
						c.beam = append(c.beam, score.Beam{Number: 2, Value: v})
					}
				}
			}
			run = nil
		}
		for _, c := range cs {
			short := !c.rest && flags(noteType(c.notes[0])) > 0
			if !short || (len(run) > 0 && c.tick/beat != run[0].tick/beat) {
				flush()
			}
			if short {
				run = append(run, c)
			}
		}
		flush()
	}
}
