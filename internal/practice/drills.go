package practice

import (
	"math"
	"strconv"

	"github.com/nimrc/piano-practice-desktop/internal/music"
)

// Random is what the drills draw from.
type Random interface{ Intn(n int) int }

type ClefChoice string

const (
	TrebleClef ClefChoice = "TREBLE"
	BassClef   ClefChoice = "BASS"
	GrandStaff ClefChoice = "GRAND"
)

var ClefChoices = []ClefChoice{TrebleClef, BassClef, GrandStaff}

func (c ClefChoice) Zh() string {
	switch c {
	case BassClef:
		return "低音"
	case GrandStaff:
		return "大谱表"
	}
	return "高音"
}

type SightMode string

const (
	Single       SightMode = "SINGLE"
	IntervalMode SightMode = "INTERVAL"
	Triad        SightMode = "TRIAD"
)

var SightModes = []SightMode{Single, IntervalMode, Triad}

func (m SightMode) Zh() string {
	switch m {
	case IntervalMode:
		return "双音"
	case Triad:
		return "三和弦"
	}
	return "单音"
}

type SightConfig struct {
	Clef        ClefChoice
	Low, High   int
	Accidentals bool
	Key         music.Key
	Mode        SightMode
}

func DefaultSightConfig() SightConfig {
	return SightConfig{Clef: TrebleClef, Low: 60, High: 81, Key: music.Keys[0], Mode: Single}
}

// DefaultRange is a clef's starting range.
func DefaultRange(c ClefChoice) (int, int) {
	switch c {
	case BassClef:
		return 40, 60
	case GrandStaff:
		return 43, 79
	}
	return 60, 81
}

// AllowedRange is the widest range offered for a clef.
func AllowedRange(c ClefChoice) (int, int) {
	switch c {
	case BassClef:
		return 33, 67
	case GrandStaff:
		return 33, 88
	}
	return 55, 88
}

type Target struct {
	Note  music.Spelled
	Clef  music.Clef
	Notes []music.Spelled
}

func (t Target) Midis() map[int]bool {
	out := map[int]bool{}
	for _, n := range t.Notes {
		out[n.Midi()] = true
	}
	return out
}

func sameMidis(a, b map[int]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

type JudgeKind int

const (
	JudgeCorrect JudgeKind = iota
	JudgePartial
	JudgeWrong
)

type Judgement struct {
	Kind       JudgeKind
	Target     Target
	ReactionMs int64
	Played     int
	Remaining  map[int]bool
}

// SightSession is the 识谱 drill: a queue of targets; the first is to play.
type SightSession struct {
	Config   SightConfig
	Pool     []Target
	random   Random
	clock    func() int64
	Queue    []Target
	played   map[int]bool
	Correct  int
	Wrong    int
	Streak   int
	Best     int
	shownAt  int64
	reaction []int64
}

const sightQueue = 4

func NewSightSession(c SightConfig, r Random, clock func() int64) *SightSession {
	s := &SightSession{Config: c, Pool: BuildPool(c), random: r, clock: clock, played: map[int]bool{}}
	s.shownAt = clock()
	for range sightQueue {
		var last *Target
		if len(s.Queue) > 0 {
			last = &s.Queue[len(s.Queue)-1]
		}
		s.Queue = append(s.Queue, s.pick(last))
	}
	return s
}

func (s *SightSession) Current() Target { return s.Queue[0] }

func (s *SightSession) Remaining() map[int]bool {
	out := map[int]bool{}
	for m := range s.Current().Midis() {
		if !s.played[m] {
			out[m] = true
		}
	}
	return out
}

// Accuracy is correct / judged; ok is false before any.
func (s *SightSession) Accuracy() (float64, bool) {
	if s.Correct+s.Wrong == 0 {
		return 0, false
	}
	return float64(s.Correct) / float64(s.Correct+s.Wrong), true
}

func (s *SightSession) AverageReactionMs() (int64, bool) {
	if len(s.reaction) == 0 {
		return 0, false
	}
	var sum int64
	for _, r := range s.reaction {
		sum += r
	}
	return sum / int64(len(s.reaction)), true
}

func (s *SightSession) OnNote(midi int) Judgement {
	t := s.Current()
	if !t.Midis()[midi] {
		s.Wrong++
		s.Streak = 0
		return Judgement{Kind: JudgeWrong, Target: t, Played: midi}
	}
	s.played[midi] = true
	if rem := s.Remaining(); len(rem) > 0 {
		return Judgement{Kind: JudgePartial, Target: t, Played: midi, Remaining: rem}
	}
	r := s.clock() - s.shownAt
	s.Correct++
	s.Streak++
	s.Best = max(s.Best, s.Streak)
	s.reaction = append(s.reaction, r)
	if len(s.reaction) > 20 {
		s.reaction = s.reaction[1:]
	}
	s.advance()
	return Judgement{Kind: JudgeCorrect, Target: t, ReactionMs: r}
}

func (s *SightSession) Skip() {
	s.Streak = 0
	s.advance()
}

func (s *SightSession) advance() {
	s.played = map[int]bool{}
	last := s.Queue[len(s.Queue)-1]
	s.Queue = append(s.Queue[1:], s.pick(&last))
	s.shownAt = s.clock()
}

func (s *SightSession) pick(avoid *Target) Target {
	if len(s.Pool) == 1 {
		return s.Pool[0]
	}
	var t Target
	for tries := 0; tries < 32; tries++ {
		t = s.Pool[s.random.Intn(len(s.Pool))]
		if avoid == nil || !sameMidis(t.Midis(), avoid.Midis()) {
			break
		}
	}
	return t
}

func clefFor(c ClefChoice, midi int) music.Clef {
	switch c {
	case BassClef:
		return music.Bass
	case GrandStaff:
		return music.AutoClef(midi)
	}
	return music.Treble
}

func singlePool(c SightConfig) []Target {
	var out []Target
	if c.Key.Fifths == 0 {
		for m := c.Low; m <= c.High; m++ {
			cl := clefFor(c.Clef, m)
			if music.IsWhiteKey(m) {
				n := music.FromMidi(m, false)
				out = append(out, Target{n, cl, []music.Spelled{n}})
			} else if c.Accidentals {
				a, b := music.FromMidi(m, false), music.FromMidi(m, true)
				out = append(out, Target{a, cl, []music.Spelled{a}}, Target{b, cl, []music.Spelled{b}})
			}
		}
		return out
	}
	dia := c.Key.DiatonicPitchClasses()
	for m := c.Low; m <= c.High; m++ {
		if dia[music.FloorMod(m, 12)] || c.Accidentals {
			n := c.Key.Spell(m)
			out = append(out, Target{n, clefFor(c.Clef, m), []music.Spelled{n}})
		}
	}
	return out
}

// BuildPool is every target the config allows.
func BuildPool(c SightConfig) []Target {
	if c.Mode == Single {
		return singlePool(c)
	}
	dia := c.Key.DiatonicPitchClasses()
	var clefs []music.Clef
	by := map[music.Clef][]music.Spelled{}
	for m := c.Low; m <= c.High; m++ {
		if !dia[music.FloorMod(m, 12)] {
			continue
		}
		cl := clefFor(c.Clef, m)
		if _, ok := by[cl]; !ok {
			clefs = append(clefs, cl)
		}
		by[cl] = append(by[cl], c.Key.Spell(m))
	}
	var out []Target
	for _, cl := range clefs {
		notes := by[cl]
		switch c.Mode {
		case IntervalMode:
			for i := range notes {
				for d := 1; d <= 5 && i+d < len(notes); d++ {
					out = append(out, Target{notes[i], cl, []music.Spelled{notes[i], notes[i+d]}})
				}
			}
		case Triad:
			for i := 0; i+4 < len(notes); i++ {
				out = append(out, Target{notes[i], cl, []music.Spelled{notes[i], notes[i+2], notes[i+4]}})
			}
		}
	}
	if len(out) == 0 {
		return singlePool(c)
	}
	return out
}

type QuizMode string

const (
	PlaySecond QuizMode = "PLAY_SECOND"
	NameShown  QuizMode = "NAME_SHOWN"
	Ear        QuizMode = "EAR"
)

var QuizModes = []QuizMode{PlaySecond, NameShown, Ear}

func (m QuizMode) Zh() string {
	switch m {
	case NameShown:
		return "识别谱上音程"
	case Ear:
		return "听辨音程"
	}
	return "弹出第二个音"
}

type QuizConfig struct {
	Mode       QuizMode
	Intervals  map[music.Interval]bool
	Directions map[music.Direction]bool
	Harmonic   bool
	Low, High  int
}

func DefaultQuizConfig() QuizConfig {
	all := map[music.Interval]bool{}
	for _, i := range music.Intervals {
		all[i] = true
	}
	return QuizConfig{Mode: PlaySecond, Intervals: all, Directions: map[music.Direction]bool{music.Up: true}, Low: 48, High: 79}
}

type Question struct {
	Root, Second music.Spelled
	Interval     music.Interval
	Direction    music.Direction
	Clef         music.Clef
}

type QuizKind int

const (
	QuizNone QuizKind = iota
	QuizCorrect
	QuizWrong
	QuizPartial
)

type QuizResult struct {
	Kind     QuizKind
	Question Question
	Played   int
	Chosen   music.Interval
}

type IntervalQuiz struct {
	Config   QuizConfig
	random   Random
	Question Question
	Correct  int
	Wrong    int
	Streak   int
	pressed  map[int]bool
	Missed   bool
}

func NewIntervalQuiz(c QuizConfig, r Random) *IntervalQuiz {
	q := &IntervalQuiz{Config: c, random: r, pressed: map[int]bool{}}
	q.Question = q.next(nil)
	return q
}

func (q *IntervalQuiz) Accuracy() (float64, bool) {
	if q.Correct+q.Wrong == 0 {
		return 0, false
	}
	return float64(q.Correct) / float64(q.Correct+q.Wrong), true
}

// OnNote judges a key; QuizNone when it is ignored.
func (q *IntervalQuiz) OnNote(midi int) QuizResult {
	x := q.Question
	switch q.Config.Mode {
	case Ear:
		return QuizResult{}
	case PlaySecond:
		if midi == x.Second.Midi() {
			return q.markCorrect()
		}
		if midi == x.Root.Midi() {
			return QuizResult{}
		}
		return q.markWrong(midi, 0)
	}
	if midi != x.Root.Midi() && midi != x.Second.Midi() {
		return q.markWrong(midi, 0)
	}
	q.pressed[midi] = true
	if q.pressed[x.Root.Midi()] && q.pressed[x.Second.Midi()] {
		return q.markCorrect()
	}
	return QuizResult{Kind: QuizPartial}
}

func (q *IntervalQuiz) Answer(i music.Interval) QuizResult {
	if i == q.Question.Interval {
		return q.markCorrect()
	}
	return q.markWrong(0, i)
}

func (q *IntervalQuiz) NextQuestion() {
	prev := q.Question
	q.Question = q.next(&prev)
	q.pressed = map[int]bool{}
	q.Missed = false
}

func (q *IntervalQuiz) markCorrect() QuizResult {
	x := q.Question
	if !q.Missed {
		q.Correct++
		q.Streak++
	}
	q.NextQuestion()
	return QuizResult{Kind: QuizCorrect, Question: x}
}

func (q *IntervalQuiz) markWrong(played int, chosen music.Interval) QuizResult {
	if !q.Missed {
		q.Wrong++
	}
	q.Missed = true
	q.Streak = 0
	q.pressed = map[int]bool{}
	return QuizResult{Kind: QuizWrong, Question: q.Question, Played: played, Chosen: chosen}
}

func (q *IntervalQuiz) next(prev *Question) Question {
	var intervals []music.Interval
	for _, i := range music.Intervals {
		if q.Config.Intervals[i] {
			intervals = append(intervals, i)
		}
	}
	var dirs []music.Direction
	for _, d := range []music.Direction{music.Up, music.Down} {
		if q.Config.Directions[d] {
			dirs = append(dirs, d)
		}
	}
	var roots []int
	for m := q.Config.Low; m <= q.Config.High; m++ {
		if music.IsWhiteKey(m) {
			roots = append(roots, m)
		}
	}
	if len(intervals) == 0 || len(dirs) == 0 || len(roots) == 0 {
		return Question{Root: music.Parse("C4"), Second: music.Parse("G4"), Interval: 7, Clef: music.Treble}
	}
	var last Question
	for range 500 {
		iv := intervals[q.random.Intn(len(intervals))]
		dir := dirs[q.random.Intn(len(dirs))]
		root := music.FromMidi(roots[q.random.Intn(len(roots))], false)
		second, ok := music.SpellInterval(root, iv, dir)
		if !ok || second.Accidental < -1 || second.Accidental > 1 || second.Midi() < q.Config.Low || second.Midi() > q.Config.High {
			continue
		}
		clef := music.Bass
		if min(root.Midi(), second.Midi()) >= 57 {
			clef = music.Treble
		}
		if !fits(root, clef) || !fits(second, clef) {
			continue
		}
		x := Question{Root: root, Second: second, Interval: iv, Direction: dir, Clef: clef}
		last = x
		if prev != nil && x.Root == prev.Root && x.Interval == prev.Interval && len(intervals)+len(roots) > 2 {
			continue
		}
		return x
	}
	return last
}

// fits keeps a note within three ledger lines of the staff.
func fits(n music.Spelled, c music.Clef) bool {
	b, t := music.StaffRange(c)
	return n.Step() >= b-6 && n.Step() <= t+6
}

// Rhythm: a key's deviation from the nearest grid point.

const OnTimeMs = 25.0

type RhythmHit struct {
	Beat        int64
	DeviationMs float64
}

func (h RhythmHit) Verdict() string {
	if math.Abs(h.DeviationMs) <= OnTimeMs {
		return "准"
	}
	if h.DeviationMs < 0 {
		return "快 " + itoa(int(math.Round(-h.DeviationMs))) + " ms"
	}
	return "慢 " + itoa(int(math.Round(h.DeviationMs))) + " ms"
}

// Deviation of a press at beatPosition (fractional beats since the
// metronome began) from the nearest of subdivision points a beat.
func Deviation(beatPosition, beatMs float64, subdivision int) RhythmHit {
	grid := beatPosition * float64(subdivision)
	nearest := math.Floor(grid + 0.5)
	return RhythmHit{Beat: int64(nearest), DeviationMs: (grid - nearest) / float64(subdivision) * beatMs}
}

// TapTempo averages the last few intervals; a long pause starts over.
type TapTempo struct {
	taps []int64
}

const (
	TapMin = 30
	TapMax = 240
)

func (t *TapTempo) Tap(nowMs int64) (int, bool) {
	if n := len(t.taps); n > 0 && nowMs-t.taps[n-1] > 2000 {
		t.taps = nil
	}
	t.taps = append(t.taps, nowMs)
	for len(t.taps) > 5 {
		t.taps = t.taps[1:]
	}
	if len(t.taps) < 2 {
		return 0, false
	}
	avg := float64(t.taps[len(t.taps)-1]-t.taps[0]) / float64(len(t.taps)-1)
	return min(TapMax, max(TapMin, int(math.Round(60000/avg)))), true
}

func itoa(n int) string { return strconv.Itoa(n) }
