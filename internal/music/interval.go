package music

import (
	"slices"
	"strings"
)

// Interval is a simple interval up to the octave, by semitones (1 … 12).
type Interval int

var intervalZh = []string{"小二度", "大二度", "小三度", "大三度", "纯四度", "增四度", "纯五度", "小六度", "大六度", "小七度", "大七度", "纯八度"}
var intervalShort = []string{"m2", "M2", "m3", "M3", "P4", "A4", "P5", "m6", "M6", "m7", "M7", "P8"}
var intervalNumber = []int{2, 2, 3, 3, 4, 4, 5, 6, 6, 7, 7, 8}

// Intervals lists every interval, minor second first.
var Intervals = func() []Interval {
	out := make([]Interval, 12)
	for i := range out {
		out[i] = Interval(i + 1)
	}
	return out
}()

func (i Interval) Semitones() int { return int(i) }
func (i Interval) Number() int    { return intervalNumber[i-1] }
func (i Interval) Zh() string     { return intervalZh[i-1] }
func (i Interval) Short() string  { return intervalShort[i-1] }

// IntervalBetween is the interval between two keys in either order, 0 when beyond an octave.
func IntervalBetween(a, b int) Interval {
	d := a - b
	if d < 0 {
		d = -d
	}
	if d >= 1 && d <= 12 {
		return Interval(d)
	}
	return 0
}

type Direction int

const (
	Up Direction = iota
	Down
)

func (d Direction) Zh() string {
	if d == Up {
		return "上行"
	}
	return "下行"
}

// SpellInterval spells the note interval above (or below) root with the letter
// the interval's number implies; ok is false past a double accidental.
func SpellInterval(root Spelled, i Interval, d Direction) (Spelled, bool) {
	sign := 1
	if d == Down {
		sign = -1
	}
	natural := FromStep(root.Step()+sign*(i.Number()-1), 0)
	acc := root.Midi() + sign*i.Semitones() - natural.Midi()
	if acc < -2 || acc > 2 {
		return Spelled{}, false
	}
	return natural.WithAccidental(acc), true
}

type chordShape struct {
	intervals []int
	suffix    string
	zh        string
}

var chordShapes = []chordShape{
	{[]int{0, 4, 7}, "", "大三和弦"},
	{[]int{0, 3, 7}, "m", "小三和弦"},
	{[]int{0, 3, 6}, "dim", "减三和弦"},
	{[]int{0, 4, 8}, "aug", "增三和弦"},
	{[]int{0, 4, 7, 10}, "7", "属七和弦"},
	{[]int{0, 4, 7, 11}, "maj7", "大七和弦"},
	{[]int{0, 3, 7, 10}, "m7", "小七和弦"},
	{[]int{0, 3, 6, 10}, "m7♭5", "半减七和弦"},
	{[]int{0, 3, 6, 9}, "dim7", "减七和弦"},
	{[]int{0, 2, 7}, "sus2", "挂二和弦"},
	{[]int{0, 5, 7}, "sus4", "挂四和弦"},
}

// NameChord names a chord from the sounding keys, "" for fewer than three
// pitch classes or an unknown shape.
func NameChord(midis []int, naming Naming, preferFlat bool) string {
	if len(midis) == 0 {
		return ""
	}
	classes := map[int]bool{}
	low := midis[0]
	for _, m := range midis {
		classes[FloorMod(m, 12)] = true
		low = min(low, m)
	}
	if len(classes) < 3 {
		return ""
	}
	bass := FloorMod(low, 12)
	var roots []int
	for c := range classes {
		roots = append(roots, c)
	}
	slices.SortFunc(roots, func(a, b int) int { return FloorMod(a-bass, 12) - FloorMod(b-bass, 12) })
	for _, root := range roots {
		var rel []int
		for c := range classes {
			rel = append(rel, FloorMod(c-root, 12))
		}
		slices.Sort(rel)
		for _, sh := range chordShapes {
			if !slices.Equal(sh.intervals, rel) {
				continue
			}
			rootName := FromMidi(60+root, preferFlat).Label(naming, false)
			inv := ""
			switch FloorMod(bass-root, 12) {
			case 0:
			case 3, 4:
				inv = "（第一转位）"
			case 6, 7, 8:
				inv = "（第二转位）"
			default:
				inv = "（第三转位）"
			}
			var b strings.Builder
			b.WriteString(rootName)
			if naming == Letter {
				b.WriteString(sh.suffix)
			}
			b.WriteString(" ")
			b.WriteString(sh.zh)
			b.WriteString(inv)
			return b.String()
		}
	}
	return ""
}
