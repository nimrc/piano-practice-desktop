// Package practice holds score following, scoring, accompaniment,
// recording and the drills, with no UI.
package practice

import (
	"math"
	"slices"

	"github.com/nimrc/piano-practice-desktop/internal/score"
)

type FollowMode int

const (
	Wait FollowMode = iota
	Elastic
	Tempo
)

func (m FollowMode) Zh() string {
	return [...]string{"等待", "弹性", "按速度"}[m]
}

type Tolerance string

const (
	Relaxed  Tolerance = "RELAXED"
	Standard Tolerance = "STANDARD"
	Strict   Tolerance = "STRICT"
)

var Tolerances = []Tolerance{Relaxed, Standard, Strict}

func (t Tolerance) Zh() string {
	switch t {
	case Relaxed:
		return "宽松"
	case Strict:
		return "严格"
	}
	return "标准"
}

func (t Tolerance) Ms() float64 {
	switch t {
	case Relaxed:
		return 240
	case Strict:
		return 110
	}
	return 180
}

func (t Tolerance) FullCreditMs() float64 {
	switch t {
	case Relaxed:
		return 80
	case Strict:
		return 40
	}
	return 60
}

const DefaultToleranceMs = 180.0

type FollowKind int

const (
	Ignored FollowKind = iota
	// Partial: a correct key; the step still waits for Remaining.
	Partial
	// Advanced: every key of From played; the cursor moved To.
	Advanced
	Wrong
	Finished
)

type FollowEvent struct {
	Kind      FollowKind
	Step      int // Partial, Wrong
	Remaining map[int]bool
	From, To  int
	Wrapped   bool
	Midi      int
}

// WaitFollower is 等待模式: the cursor waits on each step until every key
// of the chosen hands has been pressed, then moves on. Steps without notes
// for those hands are skipped. With a loop it wraps around.
type WaitFollower struct {
	score        *score.Score
	hands        score.HandSelection
	loop         *score.Measures
	lo, hi       int
	Position     int
	Finished     bool
	played       map[int]bool
	Mistakes     int
	CorrectSteps int
	missed       map[int]bool
}

func NewWaitFollower(s *score.Score, hands score.HandSelection, loop *score.Measures) *WaitFollower {
	f := &WaitFollower{score: s, hands: hands, loop: loop, played: map[int]bool{}, missed: map[int]bool{}}
	f.lo, f.hi = s.StepRange(loop)
	f.Position = f.nextPlayable(f.lo)
	f.Finished = f.Position < 0
	return f
}

func (f *WaitFollower) Expected(i int) map[int]bool {
	return f.score.Expected(f.score.Steps[i], f.hands)
}

// Remaining is the keys of the current step not played yet.
func (f *WaitFollower) Remaining() map[int]bool {
	out := map[int]bool{}
	if f.Position < 0 {
		return out
	}
	for m := range f.Expected(f.Position) {
		if !f.played[m] {
			out[m] = true
		}
	}
	return out
}

func (f *WaitFollower) OnNoteOn(midi int) FollowEvent {
	if f.Finished {
		return FollowEvent{Kind: Ignored}
	}
	want := f.Expected(f.Position)
	if !want[midi] {
		if f.score.Graces(f.score.Steps[f.Position], f.hands)[midi] {
			return FollowEvent{Kind: Ignored}
		}
		f.Mistakes++
		f.missed[f.Position] = true
		return FollowEvent{Kind: Wrong, Step: f.Position, Midi: midi}
	}
	if f.played[midi] {
		return FollowEvent{Kind: Ignored}
	}
	f.played[midi] = true
	if rem := f.Remaining(); len(rem) > 0 {
		return FollowEvent{Kind: Partial, Step: f.Position, Remaining: rem}
	}
	if !f.missed[f.Position] {
		f.CorrectSteps++
	}
	return f.advance()
}

// Skip moves on as if the step had been played.
func (f *WaitFollower) Skip() FollowEvent {
	if f.Finished {
		return FollowEvent{Kind: Ignored}
	}
	return f.advance()
}

func (f *WaitFollower) advance() FollowEvent {
	from := f.Position
	f.played = map[int]bool{}
	if next := f.nextPlayable(from + 1); next >= 0 {
		f.Position = next
		return FollowEvent{Kind: Advanced, From: from, To: next}
	}
	if f.loop != nil {
		first := f.nextPlayable(f.lo)
		if first < 0 {
			f.Finished = true
			return FollowEvent{Kind: Finished, From: from}
		}
		f.Position = first
		f.missed = map[int]bool{}
		return FollowEvent{Kind: Advanced, From: from, To: first, Wrapped: true}
	}
	f.Finished = true
	return FollowEvent{Kind: Finished, From: from}
}

func (f *WaitFollower) nextPlayable(from int) int {
	for i := max(from, f.lo); i < f.hi; i++ {
		if len(f.Expected(i)) > 0 {
			return i
		}
	}
	return -1
}

type TempoKind int

const (
	Hit TempoKind = iota
	WrongKey
	Missed
	Moved
)

type TempoEvent struct {
	Kind        TempoKind
	Step        int
	Midi        int
	Midis       map[int]bool
	DeviationMs float64
}

// TempoFollower is 按速度跟弹: one pass over a region following the
// metronome. A key counts for the nearest step within tolerance that still
// expects it; a step's unplayed keys are missed once the clock passed it by
// the tolerance. Times are whole notes since the region began.
type TempoFollower struct {
	score        *score.Score
	hands        score.HandSelection
	msPerWhole   float64
	ToleranceMs  float64
	regionStart  float64
	regionLength float64
	steps        []score.Step
	tolerance    float64
	pending      []map[int]bool
	settledUpTo  int
	lastElapsed  float64
	Cursor       int
	Hits, Misses int
	Wrongs       int
}

func NewTempoFollower(s *score.Score, hands score.HandSelection, region *score.Measures, msPerWhole, toleranceMs float64) *TempoFollower {
	start, end := s.Span(region)
	f := &TempoFollower{score: s, hands: hands, msPerWhole: msPerWhole, ToleranceMs: toleranceMs,
		regionStart: start, regionLength: end - start, steps: s.StepsIn(region), tolerance: toleranceMs / msPerWhole,
		settledUpTo: -1, Cursor: -1}
	for _, st := range f.steps {
		f.pending = append(f.pending, s.Expected(st, hands))
	}
	return f
}

func (f *TempoFollower) Finished() bool { return f.lastElapsed >= f.regionLength+f.tolerance }

func (f *TempoFollower) rel(i int) float64 { return f.steps[i].Time - f.regionStart }

// AdvanceTo moves the clock; it returns cursor moves and misses in order.
func (f *TempoFollower) AdvanceTo(elapsed float64) []TempoEvent {
	var out []TempoEvent
	f.lastElapsed = elapsed
	until := elapsed - f.tolerance
	if f.Finished() {
		until = math.MaxFloat64
	}
	for f.settledUpTo+1 < len(f.steps) && f.rel(f.settledUpTo+1) <= until {
		f.settledUpTo++
		if left := f.pending[f.settledUpTo]; len(left) > 0 {
			f.Misses += len(left)
			out = append(out, TempoEvent{Kind: Missed, Step: f.steps[f.settledUpTo].Index, Midis: left})
			f.pending[f.settledUpTo] = map[int]bool{}
		}
	}
	if cur := lastAtOrBefore(f.steps, f.regionStart, elapsed); cur >= 0 && f.steps[cur].Index != f.Cursor {
		f.Cursor = f.steps[cur].Index
		out = append(out, TempoEvent{Kind: Moved, Step: f.Cursor})
	}
	return out
}

func lastAtOrBefore(steps []score.Step, start, t float64) int {
	for i := len(steps) - 1; i >= 0; i-- {
		if steps[i].Time-start <= t+1e-9 {
			return i
		}
	}
	return -1
}

// OnNoteOn judges a key at elapsed; ok is false when finished, or for a
// grace note's key near its step.
func (f *TempoFollower) OnNoteOn(midi int, elapsed float64) (TempoEvent, bool) {
	if len(f.steps) == 0 || f.Finished() {
		return TempoEvent{}, false
	}
	best, bestDist := -1, math.MaxFloat64
	for i := range f.steps {
		d := math.Abs(f.rel(i) - elapsed)
		if d <= f.tolerance && f.pending[i][midi] && d < bestDist {
			best, bestDist = i, d
		}
	}
	if best >= 0 {
		delete(f.pending[best], midi)
		f.Hits++
		return TempoEvent{Kind: Hit, Step: f.steps[best].Index, Midi: midi, DeviationMs: (elapsed - f.rel(best)) * f.msPerWhole}, true
	}
	for i, st := range f.steps {
		if math.Abs(f.rel(i)-elapsed) <= f.tolerance && f.score.Graces(st, f.hands)[midi] {
			return TempoEvent{}, false
		}
	}
	near := max(0, lastAtOrBefore(f.steps, f.regionStart, elapsed+f.tolerance))
	f.Wrongs++
	return TempoEvent{Kind: WrongKey, Step: f.steps[near].Index, Midi: midi}, true
}

// ElasticFollower is 弹性跟弹: a virtual clock at the target tempo that
// stalls at the end of a step's tolerance instead of dropping missed
// notes, and resumes once the student plays the overdue keys.
type ElasticFollower struct {
	score          *score.Score
	hands          score.HandSelection
	msPerWhole     float64
	ToleranceMs    float64
	regionStart    float64
	regionLength   float64
	steps          []score.Step
	tolerance      float64
	pending        []map[int]bool
	stalledSteps   map[int]bool
	stalledAt      int
	VirtualElapsed float64
	Cursor         int
	Hits, Wrongs   int
	Hesitations    int
}

func NewElasticFollower(s *score.Score, hands score.HandSelection, region *score.Measures, msPerWhole, toleranceMs float64) *ElasticFollower {
	start, end := s.Span(region)
	f := &ElasticFollower{score: s, hands: hands, msPerWhole: msPerWhole, ToleranceMs: toleranceMs, regionStart: start,
		regionLength: end - start, steps: s.StepsIn(region), tolerance: toleranceMs / msPerWhole,
		stalledSteps: map[int]bool{}, stalledAt: -1, Cursor: -1}
	for _, st := range f.steps {
		f.pending = append(f.pending, s.Expected(st, hands))
	}
	return f
}

func (f *ElasticFollower) rel(i int) float64 { return f.steps[i].Time - f.regionStart }

func (f *ElasticFollower) Stalled() bool {
	return f.stalledAt >= 0 && f.stalledAt < len(f.pending) && len(f.pending[f.stalledAt]) > 0
}

func (f *ElasticFollower) Finished() bool {
	for _, p := range f.pending {
		if len(p) > 0 {
			return false
		}
	}
	return f.VirtualElapsed >= f.regionLength+f.tolerance
}

func (f *ElasticFollower) AdvanceBy(dt float64) []TempoEvent {
	var out []TempoEvent
	if f.Finished() {
		return out
	}
	target := f.VirtualElapsed + max(0, dt)
	earliest := slices.IndexFunc(f.pending, func(p map[int]bool) bool { return len(p) > 0 })
	if earliest >= 0 {
		limit := f.rel(earliest) + f.tolerance
		if target > limit {
			target = limit
			f.stalledAt = earliest
			if !f.stalledSteps[earliest] {
				f.stalledSteps[earliest] = true
				f.Hesitations++
			}
		} else if f.stalledAt != earliest || target < limit-1e-12 {
			f.stalledAt = -1
		}
	} else {
		f.stalledAt = -1
	}
	f.VirtualElapsed = target
	if cur := lastAtOrBefore(f.steps, f.regionStart, f.VirtualElapsed); cur >= 0 && f.steps[cur].Index != f.Cursor {
		f.Cursor = f.steps[cur].Index
		out = append(out, TempoEvent{Kind: Moved, Step: f.Cursor})
	}
	return out
}

func (f *ElasticFollower) OnNoteOn(midi int) (TempoEvent, bool) {
	if len(f.steps) == 0 || f.Finished() {
		return TempoEvent{}, false
	}
	active := -1
	if f.Stalled() {
		active = f.stalledAt
	}
	if active >= 0 && f.pending[active][midi] {
		delete(f.pending[active], midi)
		f.Hits++
		if len(f.pending[active]) == 0 {
			f.stalledAt = -1
		}
		return TempoEvent{Kind: Hit, Step: f.steps[active].Index, Midi: midi, DeviationMs: f.ToleranceMs * 0.85}, true
	}
	best, bestDist := -1, math.MaxFloat64
	for i := range f.steps {
		d := math.Abs(f.rel(i) - f.VirtualElapsed)
		if d <= f.tolerance+1e-9 && f.pending[i][midi] && d < bestDist {
			best, bestDist = i, d
		}
	}
	if best >= 0 {
		delete(f.pending[best], midi)
		f.Hits++
		if best == f.stalledAt && len(f.pending[best]) == 0 {
			f.stalledAt = -1
		}
		return TempoEvent{Kind: Hit, Step: f.steps[best].Index, Midi: midi, DeviationMs: (f.VirtualElapsed - f.rel(best)) * f.msPerWhole}, true
	}
	for i, st := range f.steps {
		if math.Abs(f.rel(i)-f.VirtualElapsed) <= f.tolerance+1e-9 && f.score.Graces(st, f.hands)[midi] {
			return TempoEvent{}, false
		}
	}
	near := active
	if near < 0 {
		near = max(0, lastAtOrBefore(f.steps, f.regionStart, f.VirtualElapsed+f.tolerance))
	}
	f.Wrongs++
	return TempoEvent{Kind: WrongKey, Step: f.steps[near].Index, Midi: midi}, true
}

type EarlyRelease struct {
	Step, Midi int
	HeldRatio  float64
}

// HoldChecker checks that long notes are held for most of their length.
type HoldChecker struct {
	score      *score.Score
	hands      score.HandSelection
	msPerWhole float64
	minWhole   float64
	minRatio   float64
	lo, hi     int
	regionEnd  float64
	hasRegion  bool
	active     map[int]hold
	evaluated  int
	passed     int
}

type hold struct {
	step       int
	expectedMs float64
	startMs    float64
}

func NewHoldChecker(s *score.Score, hands score.HandSelection, region *score.Measures, msPerWhole float64) *HoldChecker {
	h := &HoldChecker{score: s, hands: hands, msPerWhole: msPerWhole, minWhole: 0.5, minRatio: 0.55, active: map[int]hold{}, hasRegion: region != nil}
	h.lo, h.hi = s.StepRange(region)
	_, h.regionEnd = s.Span(region)
	return h
}

// Accuracy is the percent of long notes held long enough; ok is false before any.
func (h *HoldChecker) Accuracy() (int, bool) {
	if h.evaluated == 0 {
		return 0, false
	}
	return min(100, max(0, int(math.Round(100*float64(h.passed)/float64(h.evaluated))))), true
}

func (h *HoldChecker) OnNoteOn(step, midi int, nowMs float64) {
	if step < h.lo || step >= h.hi || step >= len(h.score.Steps) {
		return
	}
	st := h.score.Steps[step]
	i := slices.IndexFunc(st.Notes, func(n score.StepNote) bool {
		return n.Midi == midi && h.hands.Includes(n.Hand) && !n.TieContinuation && !n.Grace
	})
	if i < 0 {
		return
	}
	eff := st.Notes[i].Duration
	if h.hasRegion {
		eff = min(eff, max(0, h.regionEnd-st.Time))
	}
	if eff < h.minWhole {
		return
	}
	if prev, ok := h.active[midi]; ok {
		delete(h.active, midi)
		h.evaluated++
		if h.ratio(prev, nowMs) >= h.minRatio {
			h.passed++
		}
	}
	h.active[midi] = hold{step: step, expectedMs: eff * h.msPerWhole, startMs: nowMs}
}

func (h *HoldChecker) ratio(x hold, nowMs float64) float64 {
	if x.expectedMs <= 0 {
		return 1
	}
	return max(0, nowMs-x.startMs) / x.expectedMs
}

func (h *HoldChecker) OnNoteOff(midi int, nowMs float64) (EarlyRelease, bool) {
	x, ok := h.active[midi]
	if !ok {
		return EarlyRelease{}, false
	}
	delete(h.active, midi)
	h.evaluated++
	r := h.ratio(x, nowMs)
	if r < h.minRatio {
		return EarlyRelease{Step: x.step, Midi: midi, HeldRatio: r}, true
	}
	h.passed++
	return EarlyRelease{}, false
}

func (h *HoldChecker) Finish() {
	h.evaluated += len(h.active)
	h.passed += len(h.active)
	h.active = map[int]hold{}
}
