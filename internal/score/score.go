package score

import (
	"math"
	"slices"
	"sort"
	"strconv"
)

type Hand int

const (
	Right Hand = iota
	Left
	Teacher
)

// HandSelection is which hands the student plays.
type HandSelection string

const (
	RightHand HandSelection = "RIGHT"
	LeftHand  HandSelection = "LEFT"
	BothHands HandSelection = "BOTH"
)

func (h HandSelection) Zh() string {
	switch h {
	case RightHand:
		return "右手"
	case LeftHand:
		return "左手"
	}
	return "双手"
}

func (h HandSelection) Includes(hand Hand) bool {
	switch hand {
	case Teacher:
		return false
	case Right:
		return h != LeftHand
	}
	return h != RightHand
}

// StepNote is one note of a cursor step. A tie continuation is held, not
// played again; Duration is how long it sounds in whole notes (the whole
// tied length for a tie start); Finger the printed fingering, 0 for none.
type StepNote struct {
	Midi            int
	Hand            Hand
	TieContinuation bool
	Duration        float64
	Finger          int
	Slur            bool
	Grace           bool
}

// Step is everything that starts at Time (whole notes from the start,
// repeats unrolled, so Measure can go back). Offset is Time within the
// measure.
type Step struct {
	Index   int
	Measure int
	Time    float64
	Offset  float64
	Notes   []StepNote
}

type TimeSignature struct {
	Beats, BeatType int
}

// Measures is an inclusive range of measures.
type Measures struct{ Lo, Hi int }

func (m Measures) Contains(i int) bool { return i >= m.Lo && i <= m.Hi }

// Score is a score as the cursor walks it. Signatures has one entry per
// measure; the first's beat unit is the metronome's for the whole piece.
type Score struct {
	Steps      []Step
	EndTime    float64
	Signatures []TimeSignature
}

func NewScore(steps []Step, end float64, sigs []TimeSignature) *Score {
	if len(sigs) == 0 {
		sigs = []TimeSignature{{4, 4}}
	}
	return &Score{Steps: steps, EndTime: end, Signatures: sigs}
}

func (s *Score) BeatUnit() int    { return s.Signatures[0].BeatType }
func (s *Score) BeatsPerBar() int { return s.Signatures[0].Beats }

func (s *Score) MeasureCount() int {
	n := 0
	for _, st := range s.Steps {
		n = max(n, st.Measure+1)
	}
	if len(s.Signatures) > 1 {
		n = max(n, len(s.Signatures))
	}
	return n
}

func (s *Score) Signature(m int) TimeSignature {
	if m >= 0 && m < len(s.Signatures) {
		return s.Signatures[m]
	}
	return s.Signatures[len(s.Signatures)-1]
}

// BeatsIn is the length of measure in metronome beats, for the count-in.
func (s *Score) BeatsIn(m int) int {
	sig := s.Signature(m)
	return max(1, sig.Beats*s.BeatUnit()/sig.BeatType)
}

// Expected is the keys of step the chosen hands must play.
func (s *Score) Expected(st Step, hands HandSelection) map[int]bool {
	out := map[int]bool{}
	for _, n := range st.Notes {
		if hands.Includes(n.Hand) && !n.TieContinuation && !n.Grace {
			out[n.Midi] = true
		}
	}
	return out
}

// Graces is the grace-note keys of step: neither hits nor mistakes.
func (s *Score) Graces(st Step, hands HandSelection) map[int]bool {
	out := map[int]bool{}
	for _, n := range st.Notes {
		if hands.Includes(n.Hand) && n.Grace {
			out[n.Midi] = true
		}
	}
	return out
}

func (s *Score) HasTeacher() bool {
	for _, st := range s.Steps {
		for _, n := range st.Notes {
			if n.Hand == Teacher {
				return true
			}
		}
	}
	return false
}

// WithStudentHand gives every student note to hand, for one-hand pieces.
func (s *Score) WithStudentHand(hand Hand) *Score {
	steps := make([]Step, len(s.Steps))
	for i, st := range s.Steps {
		st.Notes = slices.Clone(st.Notes)
		for j := range st.Notes {
			if st.Notes[j].Hand != Teacher {
				st.Notes[j].Hand = hand
			}
		}
		steps[i] = st
	}
	return &Score{Steps: steps, EndTime: s.EndTime, Signatures: s.Signatures}
}

// StepRange is the steps [lo, hi) of region (nil for all). With repeats a
// measure occurs more than once: this is the unbroken run inside region
// covering the most of its measures, the earliest on a tie.
func (s *Score) StepRange(region *Measures) (int, int) {
	if region == nil {
		return 0, len(s.Steps)
	}
	bestLo, bestHi, bestCover := 0, 0, 0
	for i := 0; i < len(s.Steps); i++ {
		if !region.Contains(s.Steps[i].Measure) {
			continue
		}
		start := i
		for i+1 < len(s.Steps) && region.Contains(s.Steps[i+1].Measure) {
			i++
		}
		cover := map[int]bool{}
		for k := start; k <= i; k++ {
			cover[s.Steps[k].Measure] = true
		}
		if len(cover) > bestCover {
			bestLo, bestHi, bestCover = start, i+1, len(cover)
		}
	}
	return bestLo, bestHi
}

// Span is the whole-note span of region: its first step to the step after it.
func (s *Score) Span(region *Measures) (float64, float64) {
	if region == nil {
		return 0, s.EndTime
	}
	lo, hi := s.StepRange(region)
	if lo >= hi {
		return 0, 0
	}
	end := s.EndTime
	if hi < len(s.Steps) {
		end = s.Steps[hi].Time
	}
	return s.Steps[lo].Time, end
}

func (s *Score) StepsIn(region *Measures) []Step {
	lo, hi := s.StepRange(region)
	return s.Steps[lo:hi]
}

// FirstMeasure is the measure the region's pass starts in.
func (s *Score) FirstMeasure(region *Measures) int {
	lo, hi := s.StepRange(region)
	if lo >= hi {
		return 0
	}
	return s.Steps[lo].Measure
}

// Downbeats are the beats (metronome unit, from the region start) where a bar begins.
func (s *Score) Downbeats(region *Measures) map[int64]bool {
	lo, hi := s.StepRange(region)
	out := map[int64]bool{0: true}
	if lo >= hi {
		return out
	}
	start := s.Steps[lo].Time
	for i := lo; i < hi; i++ {
		if i == lo || s.Steps[i].Measure != s.Steps[i-1].Measure {
			beat := (s.Steps[i].Time - start) * float64(s.BeatUnit())
			whole := math.Round(beat)
			if math.Abs(beat-whole) < 1e-6 {
				out[int64(whole)] = true
			}
		}
	}
	return out
}

// Loaded is a parsed score: the sheet to engrave and the steps to follow.
type Loaded struct {
	Title      string
	Sheet      *Sheet
	Score      *Score
	Measures   int
	QuarterBpm float64
}

// Load parses MusicXML text.
func Load(text string) (*Loaded, error) {
	sh, err := Parse(text)
	if err != nil {
		return nil, err
	}
	sc := Steps(sh)
	return &Loaded{Title: sh.Title, Sheet: sh, Score: sc, Measures: len(sh.Parts[0].Measures), QuarterBpm: sh.QuarterBpm}, nil
}

// PlayOrder is measure indices in playing order: each backward repeat jumps
// once to the last forward repeat; on the second pass the bars of a first
// ending are skipped.
func PlayOrder(ms []*Measure) []int {
	var out []int
	start := 0
	done := map[int]bool{}
	secondPass := false
	open := ""
	for i := 0; i < len(ms); {
		m := ms[i]
		var marks []Barline
		for _, b := range []Barline{m.Left, m.Right} {
			if b.Ending != "" {
				marks = append(marks, b)
			}
		}
		for _, b := range marks {
			if b.EndType == "start" {
				open = b.Ending
			}
		}
		ending := open
		if ending == "" && len(marks) > 0 {
			ending = marks[0].Ending
		}
		for _, b := range marks {
			if b.EndType != "start" {
				open = ""
			}
		}
		if secondPass && endingHas(ending, 1) && !endingHas(ending, 2) {
			i++
			continue
		}
		if ending != "" && !endingHas(ending, 1) {
			secondPass = false
		}
		if m.Left.Repeat == "forward" || m.Right.Repeat == "forward" {
			start = i
		}
		out = append(out, i)
		if m.Left.Repeat == "backward" || m.Right.Repeat == "backward" {
			if !done[i] {
				done[i] = true
				secondPass = true
				i = start
				continue
			}
			secondPass = false
		}
		i++
	}
	return out
}

// endingHas reports whether an ending number list ("1", "1, 2") names n.
func endingHas(list string, n int) bool {
	num := 0
	has := false
	for _, r := range list + "," {
		if r >= '0' && r <= '9' {
			num = num*10 + int(r-'0')
			has = true
			continue
		}
		if has && num == n {
			return true
		}
		num, has = 0, false
	}
	return false
}

// Steps walks the sheet as the cursor does: every part, repeats unrolled,
// hand R/L from the staff of the first part and Teacher for later parts.
func Steps(sh *Sheet) *Score {
	first := sh.Parts[0].Measures
	order := PlayOrder(first)
	type at struct {
		notes   []StepNote
		measure int
		offset  float64
		set     bool
	}
	steps := map[float64]*at{}
	key := func(t float64) float64 { return math.Round(t*1e6) / 1e6 }
	get := func(t float64) *at {
		k := key(t)
		a := steps[k]
		if a == nil {
			a = &at{}
			steps[k] = a
		}
		return a
	}
	end := 0.0
	for pi, part := range sh.Parts {
		offset := 0.0
		for _, mi := range order {
			if mi >= len(part.Measures) {
				continue
			}
			m := part.Measures[mi]
			length := m.Length
			if mi < len(first) {
				length = max(length, first[mi].Length)
			}
			for _, n := range m.Notes {
				t := offset + n.Offset
				a := get(t)
				if !a.set {
					a.measure, a.offset, a.set = mi, n.Offset, true
				}
				if n.Rest {
					continue
				}
				hand := Right
				switch {
				case pi >= 1:
					hand = Teacher
				case n.Staff >= 2:
					hand = Left
				}
				a.notes = append(a.notes, StepNote{Midi: n.Midi, Hand: hand, TieContinuation: n.TieStop, Duration: n.Length, Finger: finger(n.Finger), Slur: len(n.Slurs) > 0, Grace: n.Grace})
			}
			offset += length
		}
		end = max(end, offset)
	}
	times := make([]float64, 0, len(steps))
	for t := range steps {
		times = append(times, t)
	}
	sort.Float64s(times)
	out := make([]Step, 0, len(times))
	for i, t := range times {
		a := steps[t]
		out = append(out, Step{Index: i, Measure: a.measure, Time: t, Offset: a.offset, Notes: a.notes})
	}
	fixTies(out)
	var sigs []TimeSignature
	sig := TimeSignature{4, 4}
	for _, m := range first {
		if m.Time != nil {
			sig = *m.Time
		}
		sigs = append(sigs, sig)
	}
	return NewScore(out, end, sigs)
}

// fixTies sets each tie start's duration to its whole tied length, walking
// the steps in time order (pointers taken while building can go stale).
func fixTies(steps []Step) {
	type ref struct{ step, note int }
	open := map[[2]int]ref{} // hand, midi
	for si := range steps {
		for ni := range steps[si].Notes {
			n := &steps[si].Notes[ni]
			if n.Grace {
				continue
			}
			k := [2]int{int(n.Hand), n.Midi}
			if n.TieContinuation {
				if r, ok := open[k]; ok {
					s := &steps[r.step].Notes[r.note]
					// Only extend when this continuation starts where the tied length so far ends.
					if math.Abs(steps[r.step].Time+s.Duration-steps[si].Time) < 1e-6 {
						s.Duration += n.Duration
					}
				}
				continue
			}
			open[k] = ref{si, ni}
		}
	}
}

func finger(f string) int {
	for _, r := range f {
		if r >= '1' && r <= '5' {
			n, _ := strconv.Atoi(string(r))
			return n
		}
	}
	return 0
}
