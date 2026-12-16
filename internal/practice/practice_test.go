package practice

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/nimrc/piano-practice-desktop/content"
	"github.com/nimrc/piano-practice-desktop/internal/music"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

func step(i, m int, t float64, notes ...score.StepNote) score.Step {
	return score.Step{Index: i, Measure: m, Time: t, Notes: notes}
}

func rn(midi int, d float64) score.StepNote {
	return score.StepNote{Midi: midi, Hand: score.Right, Duration: d}
}

func region(lo, hi int) *score.Measures { return &score.Measures{Lo: lo, Hi: hi} }

func anyKey(m map[int]bool) int {
	for k := range m {
		return k
	}
	return -1
}

// The preparatory-drill shape: two 4/4 bars between repeat signs, then two
// 3/4 bars between repeat signs, unrolled.
func repeatsScore() *score.Score {
	bars := []struct {
		m     int
		notes []int
	}{
		{0, []int{60, 62, 64, 65}}, {1, []int{67, 65, 64, 62}}, {0, []int{60, 62, 64, 65}}, {1, []int{67, 65, 64, 62}},
		{2, []int{60, 64, 67}}, {3, []int{60}}, {2, []int{60, 64, 67}}, {3, []int{60}},
	}
	var steps []score.Step
	t := 0.0
	for _, b := range bars {
		l := 0.25
		if b.m >= 2 && len(b.notes) == 1 {
			l = 0.75
		}
		for _, n := range b.notes {
			steps = append(steps, step(len(steps), b.m, t, rn(n, l)))
			t += l
		}
	}
	return score.NewScore(steps, t, []score.TimeSignature{{Beats: 4, BeatType: 4}, {Beats: 4, BeatType: 4}, {Beats: 3, BeatType: 4}, {Beats: 3, BeatType: 4}})
}

func TestRepeatsAndMeter(t *testing.T) {
	s := repeatsScore()
	if len(s.Steps) != 24 || math.Abs(s.EndTime-7) > 1e-9 || s.MeasureCount() != 4 {
		t.Fatalf("timeline %d %v %d", len(s.Steps), s.EndTime, s.MeasureCount())
	}
	check := func(r *score.Measures, lo, hi int) {
		if a, b := s.StepRange(r); a != lo || b != hi {
			t.Errorf("StepRange(%v) = %d..%d, want %d..%d", *r, a, b, lo, hi)
		}
	}
	check(region(0, 1), 0, 16)
	check(region(2, 3), 16, 24)
	check(region(1, 1), 4, 8)
	check(region(1, 2), 12, 19)
	if a, b := s.Span(region(2, 3)); a != 4 || b != 7 {
		t.Errorf("span 2-3 = %v %v", a, b)
	}
	if s.BeatsIn(s.FirstMeasure(region(2, 3))) != 3 || s.BeatsIn(s.FirstMeasure(nil)) != 4 {
		t.Error("count-in")
	}
	got := slices.Sorted(maps.Keys(s.Downbeats(nil)))
	if !slices.Equal(got, []int64{0, 4, 8, 12, 16, 19, 22, 25}) {
		t.Errorf("downbeats %v", got)
	}
}

func TestWaitFollowerLoopsThroughRepeat(t *testing.T) {
	s := repeatsScore()
	f := NewWaitFollower(s, score.BothHands, region(2, 3))
	var played []int
	for i := range 8 {
		played = append(played, f.Position)
		e := f.OnNoteOn(anyKey(f.Remaining()))
		if i == 7 && (e.Kind != Advanced || e.From != 23 || e.To != 16 || !e.Wrapped) {
			t.Errorf("last event %+v", e)
		}
	}
	if !slices.Equal(played, []int{16, 17, 18, 19, 20, 21, 22, 23}) {
		t.Errorf("played %v", played)
	}
	f = NewWaitFollower(s, score.BothHands, nil)
	n := 0
	for !f.Finished {
		f.OnNoteOn(anyKey(f.Remaining()))
		n++
	}
	if n != 24 {
		t.Errorf("%d steps without a loop", n)
	}
}

func TestWaitFollowerWrongAndChord(t *testing.T) {
	s := score.NewScore([]score.Step{step(0, 0, 0, rn(60, 0.25), rn(64, 0.25)), step(1, 0, 0.25, rn(62, 0.25))}, 0.5, nil)
	f := NewWaitFollower(s, score.BothHands, nil)
	if e := f.OnNoteOn(61); e.Kind != Wrong || e.Midi != 61 {
		t.Errorf("wrong key %+v", e)
	}
	if e := f.OnNoteOn(60); e.Kind != Partial || !e.Remaining[64] {
		t.Errorf("first of chord %+v", e)
	}
	if e := f.OnNoteOn(60); e.Kind != Ignored {
		t.Errorf("repeated key %+v", e)
	}
	if e := f.OnNoteOn(64); e.Kind != Advanced || e.To != 1 {
		t.Errorf("chord done %+v", e)
	}
	if e := f.OnNoteOn(62); e.Kind != Finished || f.CorrectSteps != 1 {
		t.Errorf("end %+v, correct %d", e, f.CorrectSteps)
	}
}

func TestTempoFollowerThreeFourDrill(t *testing.T) {
	s := repeatsScore()
	f := NewTempoFollower(s, score.BothHands, region(2, 3), 2000, DefaultToleranceMs)
	if ev := f.AdvanceTo(0); len(ev) != 1 || ev[0].Kind != Moved || ev[0].Step != 16 {
		t.Errorf("start %+v", ev)
	}
	e1, _ := f.OnNoteOn(60, 0.75)
	e2, _ := f.OnNoteOn(60, 1.51)
	if e1.Kind != Hit || e1.Step != 19 || e2.Kind != Hit || e2.Step != 20 {
		t.Errorf("hits %+v %+v", e1, e2)
	}
	f.AdvanceTo(3.2)
	if !f.Finished() || f.Hits != 2 || f.Misses != 6 {
		t.Errorf("finished %v hits %d misses %d", f.Finished(), f.Hits, f.Misses)
	}
}

func TestElasticFollowerStallsAndResumes(t *testing.T) {
	s := score.NewScore([]score.Step{step(0, 0, 0, rn(60, 0.25)), step(1, 0, 0.25, rn(62, 0.25))}, 0.5, nil)
	f := NewElasticFollower(s, score.BothHands, nil, 2000, 180)
	f.AdvanceBy(0)
	f.AdvanceBy(0.5)
	if !f.Stalled() || f.Hesitations != 1 || f.VirtualElapsed > 0.1 {
		t.Fatalf("stalled %v hes %d at %v", f.Stalled(), f.Hesitations, f.VirtualElapsed)
	}
	if e, ok := f.OnNoteOn(60); !ok || e.Kind != Hit || e.Step != 0 {
		t.Errorf("overdue key %+v", e)
	}
	f.AdvanceBy(0.25)
	if e, ok := f.OnNoteOn(62); !ok || e.Kind != Hit {
		t.Errorf("second %+v", e)
	}
	f.AdvanceBy(1)
	if !f.Finished() || f.Wrongs != 0 {
		t.Errorf("finished %v", f.Finished())
	}
}

func TestScoring(t *testing.T) {
	var steps []score.Step
	for i := range 12 {
		steps = append(steps, step(i, i/4, float64(i)*0.25, rn(60+i, 0.25)))
	}
	s := score.NewScore(steps, 3, nil)
	p := NewPassScorer(s, score.BothHands, nil, true, 60, 180)
	for range 10 {
		d := 0.0
		p.Hit(&d)
	}
	p.Wrong(9)
	p.Missed(5, 1)
	p.Missed(6, 1)
	r := p.Result(nil)
	if r.Pitch != 77 || *r.Rhythm != 100 || !slices.Equal(r.MeasureErrors, []int{0, 2, 1}) {
		t.Errorf("result %+v", r)
	}
	p = NewPassScorer(s, score.BothHands, nil, true, 60, 180)
	for range 12 {
		d := 120.0 // halfway between full credit and the tolerance
		p.Hit(&d)
	}
	if r := p.Result(nil); *r.Rhythm != 50 || r.Overall() != 75 {
		t.Errorf("half credit %+v", r)
	}
	if HardestMeasure([][]int{{0, 1, 0}, {0, 2, 3}, {1, 0, 1}}, 3) != 2 || HardestMeasure([][]int{{0, 0}}, 3) != -1 {
		t.Error("hardest measure")
	}
	if HeatLevel(0) != 0 || HeatLevel(1) != 1 || HeatLevel(3) != 2 || HeatLevel(9) != 3 {
		t.Error("heat")
	}
}

func TestTempoScale(t *testing.T) {
	s := NewTempoScale(88, 4, 0)
	if s.Slow != 60 || s.Target != 88 || s.Max != 106 {
		t.Errorf("scale %+v", s)
	}
	if up, _ := s.Up(60); up != 63 {
		t.Errorf("up from 60 = %d", up)
	}
	if s.Percent(87) != 98 || s.Percent(88) != 100 {
		t.Error("percent")
	}
	pass := PassResult{Pitch: 95}
	if s.Next(84, pass, true, 90) != 88 || s.Next(88, pass, true, 90) != 88 || s.Next(60, PassResult{Pitch: 80}, true, 90) != 60 {
		t.Error("ladder")
	}
	// A piece slower than 60 opens at its own tempo.
	if NewTempoScale(50, 4, 0).Slow != 50 {
		t.Error("slow piece")
	}
	// 6/8 counts eighths: 慢速 is eighth 120, quarter 60.
	if NewTempoScale(176, 8, 0).Slow != 120 {
		t.Error("6/8 slow")
	}
	// 起始速度 moves 慢速, never 原速.
	if s := NewTempoScale(88, 4, 72); s.Slow != 72 || s.Target != 88 {
		t.Errorf("start 72: %+v", s)
	}
	if s := NewTempoScale(80, 4, 100); s.Slow != 80 || s.Target != 80 {
		t.Errorf("start above 原速: %+v", s)
	}
	if NewTempoScale(176, 8, 50).Slow != 100 {
		t.Error("6/8 start 50")
	}
}

func TestAccompaniment(t *testing.T) {
	l := func(m int) score.StepNote { return score.StepNote{Midi: m, Hand: score.Left, Duration: 0.5} }
	te := func(m int) score.StepNote { return score.StepNote{Midi: m, Hand: score.Teacher, Duration: 1} }
	s := score.NewScore([]score.Step{
		step(0, 0, 0, rn(72, 0.25), l(48), te(36)),
		step(1, 0, 0.25, rn(74, 0.25)),
		step(2, 0, 0.5, l(52)),
		step(3, 0, 0.75, rn(76, 0.25)),
	}, 1, nil)
	got := PlayNotes(s, score.RightHand, nil, OtherHand, TeacherPart)
	if len(got) != 3 || got[0].Channel != OtherHand || got[1].Channel != TeacherPart || got[2].Time != 0.5 {
		t.Errorf("play notes %+v", got)
	}
	// Completing step 1 in wait mode plays the skipped left-hand step 2 at tempo.
	w := WaitAccompaniment(s, score.RightHand, nil, 1, 3, 2000)
	if len(w) != 1 || w[0].Midi != 52 || w[0].DelayMs != 500 {
		t.Errorf("wait accompaniment %+v", w)
	}
	q := NewNoteQueue(got)
	if len(q.Due(0)) != 2 || len(q.Due(0.4)) != 0 || len(q.Due(1)) != 1 || !q.Done() {
		t.Error("queue")
	}
}

func TestRecordingAndSMF(t *testing.T) {
	const ms = int64(1_000_000)
	r := NewRecorder(1000 * ms)
	r.Cursor(1000*ms, 0)
	r.On(1100*ms, 60, 90, Student)
	r.On(1150*ms, 48, 70, OtherHand)
	r.Off(1400*ms, 60, Student)
	r.Off(1500*ms, 61, Student)
	ev := r.Finish(2000 * ms)
	if len(ev) != 5 || ev[len(ev)-1].TimeMs != 1000 {
		t.Errorf("events %+v", ev)
	}
	b := WriteSMF([]RecEvent{
		{TimeMs: 0, Kind: RecOn, Midi: 60, Velocity: 100}, {TimeMs: 10, Kind: RecCursor, Step: 3}, {TimeMs: 500, Kind: RecOff, Midi: 60},
		{TimeMs: 500, Kind: RecOn, Midi: 48, Velocity: 64, Channel: TeacherPart}, {TimeMs: 1000, Kind: RecOff, Midi: 48, Channel: TeacherPart},
	})
	want := []byte{0, 0xFF, 0x51, 3, 0x07, 0xA1, 0x20, 0, 0x90, 60, 100, 0x83, 0x60, 0x80, 60, 0, 0, 0x92, 48, 64, 0x83, 0x60, 0x82, 48, 0, 0, 0xFF, 0x2F, 0}
	if string(b[:4]) != "MThd" || !bytes.Equal(b[4:14], []byte{0, 0, 0, 6, 0, 0, 0, 1, 1, 0xE0}) || !bytes.Equal(b[22:], want) {
		t.Errorf("smf % x", b)
	}
	if !bytes.Equal(VarLen(16383), []byte{0xFF, 0x7F}) || SMFTicks(1000) != 960 {
		t.Error("varlen")
	}
	p := NewReplay([]RecEvent{{TimeMs: 0, Kind: RecOn, Midi: 60}, {TimeMs: 500, Kind: RecOff, Midi: 60}, {TimeMs: 250, Kind: RecCursor, Step: 1}})
	if p.DurationMs != 500 || len(p.Due(100)) != 1 || p.Due(300)[0].Kind != RecCursor || len(p.Due(1000)) != 1 || !p.Done() {
		t.Error("replay")
	}
}

func TestRhythmAndTapTempo(t *testing.T) {
	beat := 500.0
	if h := Deviation(4.06, beat, 1); h.Beat != 4 || h.Verdict() != "慢 30 ms" {
		t.Errorf("late %+v %s", h, h.Verdict())
	}
	if h := Deviation(4.9, beat, 1); h.Beat != 5 || h.Verdict() != "快 50 ms" {
		t.Errorf("early %+v", h)
	}
	if math.Abs(Deviation(1.45, beat, 2).DeviationMs+25) > 1e-6 {
		t.Error("subdivision")
	}
	var tap TapTempo
	if _, ok := tap.Tap(0); ok {
		t.Error("one tap")
	}
	if b, _ := tap.Tap(500); b != 120 {
		t.Errorf("tap %d", b)
	}
	tap.Tap(1000)
	if b, _ := tap.Tap(1900); b != 95 {
		t.Errorf("tap avg %d", b)
	}
}

func TestSightSession(t *testing.T) {
	c := DefaultSightConfig()
	clock := int64(0)
	s := NewSightSession(c, music.NewRand(7), func() int64 { return clock })
	for _, tg := range s.Pool {
		if m := tg.Note.Midi(); m < 60 || m > 81 || !music.IsWhiteKey(m) {
			t.Fatalf("pool note %d", m)
		}
	}
	first := s.Current()
	if j := s.OnNote(first.Note.Midi() + 1); j.Kind != JudgeWrong || s.Streak != 0 {
		t.Errorf("wrong %+v", j)
	}
	clock = 800
	if j := s.OnNote(first.Note.Midi()); j.Kind != JudgeCorrect || j.ReactionMs != 800 {
		t.Errorf("correct %+v", j)
	}
	if acc, _ := s.Accuracy(); acc != 0.5 {
		t.Errorf("accuracy %v", acc)
	}
	c.Mode = Triad
	if p := BuildPool(c); len(p) == 0 || len(p[0].Notes) != 3 {
		t.Errorf("triad pool %d", len(p))
	}
}

func TestIntervalQuiz(t *testing.T) {
	q := NewIntervalQuiz(DefaultQuizConfig(), music.NewRand(3))
	for range 50 {
		x := q.Question
		if music.IntervalBetween(x.Root.Midi(), x.Second.Midi()) != x.Interval || x.Second.Midi() < 48 || x.Second.Midi() > 79 {
			t.Fatalf("question %+v", x)
		}
		if r := q.OnNote(x.Root.Midi()); r.Kind != QuizNone {
			t.Errorf("root pressed %+v", r)
		}
		if r := q.OnNote(x.Second.Midi()); r.Kind != QuizCorrect {
			t.Errorf("second %+v", r)
		}
	}
	if q.Correct != 50 {
		t.Errorf("correct %d", q.Correct)
	}
	x := q.Question
	q.Answer(music.Interval(x.Interval%12 + 1))
	if q.Wrong != 1 || !q.Missed {
		t.Error("wrong answer")
	}
	q.Answer(x.Interval)
	if q.Correct != 50 {
		t.Error("a missed question is not counted correct")
	}
}

// The Entertainer ends on E5 + C6 over C2, in the notation, playback and judging.
func TestEntertainerLastChord(t *testing.T) {
	b, err := content.FS.ReadFile("scores/the-entertainer.musicxml")
	if err != nil {
		t.Fatal(err)
	}
	l, err := score.Load(string(b))
	if err != nil {
		t.Fatal(err)
	}
	if l.Measures != 40 {
		t.Fatalf("%d measures", l.Measures)
	}
	last := &score.Measures{Lo: 39, Hi: 39}
	for hands, want := range map[score.HandSelection][]int{
		score.RightHand: {76, 84}, score.LeftHand: {36}, score.BothHands: {36, 76, 84},
	} {
		var played []int
		for _, n := range PlayNotes(l.Score, hands, last, Student) {
			played = append(played, n.Midi)
		}
		slices.Sort(played)
		if !slices.Equal(played, want) {
			t.Errorf("%s plays %v, want %v", hands, played, want)
		}
		f := NewWaitFollower(l.Score, hands, last)
		if got := slices.Sorted(maps.Keys(f.Remaining())); !slices.Equal(got, want) {
			t.Errorf("%s expects %v, want %v", hands, got, want)
		}
		if e := f.OnNoteOn(72); e.Kind != Wrong {
			t.Errorf("%s: C5 %+v", hands, e)
		}
		for i, m := range want {
			if e := f.OnNoteOn(m); e.Kind == Wrong || i == len(want)-1 && e.Kind == Partial {
				t.Errorf("%s: key %d %+v", hands, m, e)
			}
		}
	}
}
