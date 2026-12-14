package practice

import (
	"math"
	"slices"

	"github.com/nimrc/piano-practice-desktop/internal/score"
)

// PassResult is one pass. Scores are 0–100; Rhythm is nil in wait mode.
// MeasureErrors counts wrong + missed per measure of the whole score.
type PassResult struct {
	Expected, Hits, Misses, Wrongs int
	Pitch                          int
	Rhythm                         *int
	MeanAbsDeviationMs             *int
	MeasureErrors                  []int
	HoldAccuracy                   *int
}

// Overall is what the speed ladder and the course compare with the pass mark.
func (r PassResult) Overall() int {
	if r.Rhythm == nil {
		return r.Pitch
	}
	return int(math.Round(float64(r.Pitch+*r.Rhythm) / 2))
}

// PassScorer collects a pass. 音准 = hits / (expected + wrong); 节奏 averages
// each hit's credit: full within fullCreditMs, falling to zero at toleranceMs.
type PassScorer struct {
	score        *score.Score
	timed        bool
	fullCreditMs float64
	toleranceMs  float64
	expected     int
	errors       []int
	deviations   []float64
	hits         int
	misses       int
	wrongs       int
}

func NewPassScorer(s *score.Score, hands score.HandSelection, region *score.Measures, timed bool, fullCreditMs, toleranceMs float64) *PassScorer {
	p := &PassScorer{score: s, timed: timed, fullCreditMs: fullCreditMs, toleranceMs: toleranceMs, errors: make([]int, s.MeasureCount())}
	for _, st := range s.StepsIn(region) {
		p.expected += len(s.Expected(st, hands))
	}
	return p
}

func (p *PassScorer) Empty() bool { return p.hits+p.misses+p.wrongs == 0 }

// Hit counts a correct key; dev is its timing in tempo modes.
func (p *PassScorer) Hit(dev *float64) {
	p.hits++
	if p.timed && dev != nil {
		p.deviations = append(p.deviations, *dev)
	}
}

func (p *PassScorer) Wrong(step int) {
	p.wrongs++
	p.mark(step, 1)
}

func (p *PassScorer) Missed(step, n int) {
	p.misses += n
	p.mark(step, n)
}

func (p *PassScorer) mark(step, n int) {
	if step < 0 || step >= len(p.score.Steps) {
		return
	}
	if m := p.score.Steps[step].Measure; m < len(p.errors) {
		p.errors[m] += n
	}
}

func (p *PassScorer) Result(hold *int) PassResult {
	pitch := 100
	if p.expected+p.wrongs > 0 {
		pitch = int(math.Round(100 * float64(p.hits) / float64(p.expected+p.wrongs)))
	}
	r := PassResult{Expected: p.expected, Hits: p.hits, Misses: p.misses, Wrongs: p.wrongs, Pitch: min(100, max(0, pitch)),
		MeasureErrors: slices.Clone(p.errors), HoldAccuracy: hold}
	if p.timed {
		rh := 0
		if len(p.deviations) > 0 {
			sum, abs := 0.0, 0.0
			for _, d := range p.deviations {
				sum += p.credit(math.Abs(d))
				abs += math.Abs(d)
			}
			rh = int(math.Round(100 * sum / float64(len(p.deviations))))
			mean := int(math.Round(abs / float64(len(p.deviations))))
			r.MeanAbsDeviationMs = &mean
		}
		r.Rhythm = &rh
	}
	return r
}

func (p *PassScorer) credit(d float64) float64 {
	if d <= p.fullCreditMs {
		return 1
	}
	if d >= p.toleranceMs {
		return 0
	}
	return 1 - (d-p.fullCreditMs)/(p.toleranceMs-p.fullCreditMs)
}

// HeatLevel buckets errors: 0 clean, 1 one, 2 two or three, 3 four or more.
func HeatLevel(errors int) int {
	switch {
	case errors <= 0:
		return 0
	case errors == 1:
		return 1
	case errors <= 3:
		return 2
	}
	return 3
}

// HardestMeasure is 练难点: the measure with the most errors over the last
// recent passes; ties go to the earlier one; -1 when nothing went wrong.
func HardestMeasure(passes [][]int, recent int) int {
	if len(passes) > recent {
		passes = passes[len(passes)-recent:]
	}
	size := 0
	for _, p := range passes {
		size = max(size, len(p))
	}
	if size == 0 {
		return -1
	}
	sum := make([]int, size)
	for _, p := range passes {
		for m, e := range p {
			sum[m] += e
		}
	}
	top := slices.Max(sum)
	if top <= 0 {
		return -1
	}
	return slices.Index(sum, top)
}

// SlowQuarterBpm is 慢速 by default: the teacher's practice tempo, quarter
// note 60. The 起始速度 setting overrides it.
const SlowQuarterBpm = 60

// MetronomeMarks are the marks on a mechanical metronome.
var MetronomeMarks = []int{
	40, 42, 44, 46, 48, 50, 52, 54, 56, 58, 60, 63, 66, 69, 72, 76, 80, 84, 88, 92, 96,
	100, 104, 108, 112, 116, 120, 126, 132, 138, 144, 152, 160, 168, 176, 184, 192, 200, 208,
}

// TempoScale is the tempo stops of a piece whose 原速 is Target beats a
// minute (in the beat unit of its time signature): the metronome marks plus
// 慢速 and 原速, up to 120% of Target.
type TempoScale struct {
	Target int
	// Slow is 慢速: the starting quarter tempo (default 60) in the piece's
	// beat unit, or the marked tempo when that is slower. Never faster than
	// written.
	Slow  int
	Max   int
	Stops []int
}

// NewTempoScale makes the scale of a piece marked target beats of beatUnit a
// minute, whose 慢速 is startQuarter quarter notes a minute (0: the default).
func NewTempoScale(target, beatUnit, startQuarter int) TempoScale {
	if startQuarter <= 0 {
		startQuarter = SlowQuarterBpm
	}
	slow := min(startQuarter*beatUnit/4, target)
	top := int(math.Round(float64(target) * 1.2))
	set := map[int]bool{target: true, slow: true}
	for _, m := range MetronomeMarks {
		set[m] = true
	}
	var stops []int
	for v := range set {
		if v <= top {
			stops = append(stops, v)
		}
	}
	slices.Sort(stops)
	return TempoScale{Target: target, Slow: slow, Max: top, Stops: stops}
}

// Up is the next stop above bpm; ok is false at the top.
func (t TempoScale) Up(bpm int) (int, bool) {
	for _, s := range t.Stops {
		if s > bpm {
			return s, true
		}
	}
	return 0, false
}

func (t TempoScale) Down(bpm int) (int, bool) {
	for i := len(t.Stops) - 1; i >= 0; i-- {
		if t.Stops[i] < bpm {
			return t.Stops[i], true
		}
	}
	return 0, false
}

// Percent is rounded down, so it reads 100% only from 原速 on.
func (t TempoScale) Percent(bpm int) int { return bpm * 100 / t.Target }

// Next is the tempo after a pass: a complete pass at the pass mark goes up one stop until 原速.
func (t TempoScale) Next(current int, r PassResult, complete bool, passScore int) int {
	if complete && r.Overall() >= passScore && current < t.Target {
		up, ok := t.Up(current)
		if !ok {
			up = t.Target
		}
		return min(t.Target, up)
	}
	return current
}
