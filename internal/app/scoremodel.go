package app

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/course"
	"github.com/nimrc/piano-practice-desktop/internal/engrave"
	"github.com/nimrc/piano-practice-desktop/internal/hostclock"
	"github.com/nimrc/piano-practice-desktop/internal/input"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
	"github.com/nimrc/piano-practice-desktop/internal/score"
	"github.com/nimrc/piano-practice-desktop/internal/store"
)

const (
	// lookaheadMs is how far ahead the app's own notes are scheduled.
	lookaheadMs = 250.0
	// gate shortens the app's notes so repeated notes re-strike.
	gate = 0.92
)

type activity int

const (
	idle activity = iota
	running
	demo
	replay
)

type markKind int

const (
	markCorrect markKind = iota
	markWrong
	markMissed
)

type noteTag struct {
	step       int
	kind, text string
}

// scoreModel is 跟弹: the state of the page, outside the view so input
// callbacks always see it current. Every change bumps v.
type scoreModel struct {
	a          *App
	v          *ui.Signal[int]
	loaded     *score.Loaded
	err        string
	pieceKey   string
	handChoice score.HandSelection
	loopOn     bool
	loopLo     int
	loopHi     int
	mode       practice.FollowMode
	keyHint    bool
	act        activity
	status     string
	wrongKey   int // -1 for none
	countIn    int // 0 for none
	lastResult *practice.PassResult
	passedNow  bool
	playing    map[int]bool
	percent    *float64
	tempo      *practice.TempoFollower
	elastic    *practice.ElasticFollower
	follower   *practice.WaitFollower
	nextStatus string
	jump       int // -1 for none
	scorer     *practice.PassScorer
	rec        *practice.Recorder
	hold       *practice.HoldChecker
	cursor     int // the step under the cursor, -1 for none
	marks      map[int]map[int]markKind
	tags       []noteTag
	frame      func(now int64) bool // the running activity's step
	stopTick   func()
	// robot is the robot hands window's view, nil when not shown or not
	// built (see handswin.go).
	robot        robotView
	previewHands bool
	demoFrom     float64
}

// robotView is what practice asks of the robot hands.
type robotView interface {
	Play(fromWhole, msPerWhole, delayMs float64)
	Stop()
	Seek(whole float64)
}

func newScoreModel(a *App) *scoreModel {
	return &scoreModel{a: a, v: ui.NewSignal(0), handChoice: score.BothHands, keyHint: true, wrongKey: -1, jump: -1, cursor: -1,
		marks: map[int]map[int]markKind{}, playing: map[int]bool{}}
}

func (m *scoreModel) bump() { m.v.Update(func(v int) int { return v + 1 }) }

func (m *scoreModel) piece() *Piece { return m.a.Piece.Peek() }
func (m *scoreModel) oneHand() bool { p := m.piece(); return p != nil && p.Hand != nil }
func (m *scoreModel) hands() score.HandSelection {
	if m.oneHand() {
		return score.BothHands
	}
	return m.handChoice
}
func (m *scoreModel) measures() int {
	if m.loaded == nil {
		return 1
	}
	return m.loaded.Score.MeasureCount()
}
func (m *scoreModel) region() *score.Measures {
	if m.loopOn && m.measures() > 1 {
		return &score.Measures{Lo: m.loopLo, Hi: m.loopHi}
	}
	return nil
}
func (m *scoreModel) busy() bool { return m.act != idle }
func (m *scoreModel) record() course.Record {
	if m.pieceKey == "" {
		return course.Record{}
	}
	return m.a.Store.Piece(m.pieceKey)
}
func (m *scoreModel) beatUnit() int {
	if m.loaded == nil {
		return 4
	}
	return m.loaded.Score.BeatUnit()
}
func (m *scoreModel) targetBpm() int {
	q := 80.0
	if p := m.piece(); p != nil && p.QuarterBpm > 0 {
		q = float64(p.QuarterBpm)
	} else if m.loaded != nil && m.loaded.QuarterBpm > 0 {
		q = m.loaded.QuarterBpm
	}
	return int(math.Round(q * float64(m.beatUnit()) / 4))
}
func (m *scoreModel) scale() practice.TempoScale {
	return practice.NewTempoScale(m.targetBpm(), m.beatUnit(), m.a.Settings.Peek().StartBpm)
}

// bpm is stored as percent of 原速; 慢速 until the student picks a speed.
func (m *scoreModel) bpm() int {
	if m.percent == nil {
		return m.scale().Slow
	}
	return min(300, max(20, int(math.Round(float64(m.targetBpm())**m.percent/100))))
}
func (m *scoreModel) msPerWhole() float64 { return 60000 / float64(m.bpm()) * float64(m.beatUnit()) }

func (m *scoreModel) setBpm(b int) {
	p := 100 * float64(b) / float64(m.targetBpm())
	m.percent = &p
	if m.pieceKey != "" {
		m.a.Store.SetTempoPercent(m.pieceKey, p)
	}
	m.bump()
}

func (m *scoreModel) setLoop(lo, hi int) {
	if lo == m.loopLo && hi == m.loopHi {
		return
	}
	m.loopLo, m.loopHi = lo, hi
	if m.loopOn {
		m.rebuild()
	} else {
		m.bump()
	}
}

func (m *scoreModel) setLoopOn(on bool) {
	if on == m.loopOn {
		return
	}
	m.loopOn = on
	m.rebuild()
}

func (m *scoreModel) setHands(h score.HandSelection) { m.handChoice = h; m.rebuild() }
func (m *scoreModel) setMode(f practice.FollowMode)  { m.mode = f; m.jump = -1; m.rebuild() }

func (m *scoreModel) label(midi int) string {
	set := m.a.Settings.Peek()
	return m.a.noteLabel(midi, set)
}

func (m *scoreModel) labels(midis map[int]bool) string {
	ks := keys(midis)
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = m.label(k)
	}
	return strings.Join(out, " ")
}

func keys(set map[int]bool) []int {
	out := make([]int, 0, len(set))
	for k, ok := range set {
		if ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// Piece and score.

func (m *scoreModel) pieceChanged() {
	p := m.piece()
	if p == nil {
		return
	}
	if p.Key == m.pieceKey && m.loaded != nil {
		return
	}
	m.setActivity(idle)
	m.pieceKey = p.Key
	m.percent = m.a.Store.Piece(p.Key).TempoPercent
	m.lastResult = nil
	m.passedNow = false
	l, err := score.Load(p.XML)
	if err != nil {
		m.loaded = nil
		m.err = "这份乐谱读不出来。"
		m.rebuild()
		return
	}
	if p.Hand != nil {
		l.Score = l.Score.WithStudentHand(*p.Hand)
	}
	m.loaded = l
	m.err = ""
	m.loopOn = false
	m.loopLo = 0
	m.loopHi = min(3, l.Score.MeasureCount()-1)
	m.jump = -1
	m.rebuild()
}

// rebuild starts a fresh pass: after a change of score, hands, loop, mode or
// a restart.
func (m *scoreModel) rebuild() {
	m.setActivity(idle)
	m.tempo, m.elastic, m.follower = nil, nil, nil
	m.clearMarks()
	m.wrongKey = -1
	if l := m.loaded; l != nil {
		wf := practice.NewWaitFollower(l.Score, m.hands(), m.region())
		if r := m.region(); m.jump >= 0 && m.mode == practice.Wait && (r == nil || r.Contains(m.jump)) {
			for guard := 0; !wf.Finished && l.Score.Steps[wf.Position].Measure < m.jump && guard < len(l.Score.Steps); guard++ {
				prev := wf.Position
				wf.Skip()
				if wf.Position <= prev {
					break
				}
			}
		}
		m.follower = wf
	}
	m.newWaitPass()
	f := m.follower
	if f == nil {
		m.cursor = -1
		m.bump()
		return
	}
	if f.Position >= 0 {
		m.cursor = f.Position
	}
	hint := map[practice.FollowMode]string{
		practice.Wait:    "弹出光标处的音",
		practice.Elastic: "按「开始」进入弹性跟弹",
		practice.Tempo:   "按「开始」后先数一小节预备拍",
	}[m.mode]
	switch {
	case m.nextStatus != "":
		m.status = m.nextStatus
	case f.Finished:
		m.status = "所选的手在这段没有音符"
	default:
		m.status = hint
	}
	m.nextStatus = ""
	m.previewRobot()
	m.bump()
}

// previewRobot shows, in wait mode, the hands' shape for the cursor's step.
func (m *scoreModel) previewRobot() {
	f, l := m.follower, m.loaded
	if m.robot == nil || !m.previewHands || m.mode != practice.Wait || m.act != idle || f == nil || l == nil {
		return
	}
	if f.Position >= 0 && f.Position < len(l.Score.Steps) {
		m.robot.Seek(l.Score.Steps[f.Position].Time)
	}
}

func (m *scoreModel) restart(measure int) { m.jump = measure; m.rebuild() }

func (m *scoreModel) newWaitPass() {
	m.scorer, m.rec, m.hold = nil, nil, nil
	if m.loaded != nil && m.mode == practice.Wait {
		m.scorer = practice.NewPassScorer(m.loaded.Score, m.hands(), m.region(), false, 0, 0)
	}
}

func (m *scoreModel) clearMarks() {
	m.marks = map[int]map[int]markKind{}
	m.tags = nil
}

func (m *scoreModel) mark(step int, midis []int, k markKind) {
	mm := m.marks[step]
	if mm == nil {
		mm = map[int]markKind{}
		m.marks[step] = mm
	}
	for _, x := range midis {
		mm[x] = k
	}
}

func (m *scoreModel) tag(step int, kind, text string) {
	m.tags = append(m.tags, noteTag{step, kind, text})
}

func resultLine(r practice.PassResult) string {
	b := fmt.Sprintf("音准 %d", r.Pitch)
	if r.Rhythm != nil {
		b += fmt.Sprintf(" · 节奏 %d", *r.Rhythm)
	}
	if r.HoldAccuracy != nil {
		b += fmt.Sprintf(" · 保持 %d%%", *r.HoldAccuracy)
	}
	b += fmt.Sprintf(" · 总分 %d（漏弹 %d 错音 %d", r.Overall(), r.Misses, r.Wrongs)
	if r.MeanAbsDeviationMs != nil {
		b += fmt.Sprintf("，平均偏差 %d ms", *r.MeanAbsDeviationMs)
	}
	return b + "）"
}

// finishPass saves the pass, applies the speed ladder and reports it.
func (m *scoreModel) finishPass(strictTempo bool, nanos int64) {
	sc := m.scorer
	if sc == nil {
		return
	}
	var events []practice.RecEvent
	if m.rec != nil {
		events = m.rec.Finish(nanos)
	}
	var hold *int
	if m.hold != nil {
		m.hold.Finish()
		if v, ok := m.hold.Accuracy(); ok {
			hold = &v
		}
	}
	m.scorer, m.rec, m.hold = nil, nil, nil
	if sc.Empty() {
		return
	}
	r := sc.Result(hold)
	m.lastResult = &r
	msg := "这一遍：" + resultLine(r)
	set := m.a.Settings.Peek()
	if m.pieceKey != "" {
		bpm, scale := m.bpm(), m.scale()
		at := course.Attempt{At: store.NowMs(), TempoMode: strictTempo, Hands: m.hands(), Loop: m.region(),
			Percent: scale.Percent(bpm), Bpm: bpm, Result: r, Recording: events}
		m.a.Store.AddAttempt(m.pieceKey, at)
		m.a.Version.Update(func(v int) int { return v + 1 })
		if p := m.piece(); p != nil && p.Book != "" && set.Pass.Passes(at) {
			m.passedNow = true
		}
		if strictTempo && set.AutoSpeedUp {
			next := scale.Next(bpm, r, true, set.LadderScore)
			if next != bpm {
				m.setBpm(next)
				msg += fmt.Sprintf("  → 速度提到 %s = %d", m.beatGlyph(), next)
				if next == m.targetBpm() {
					msg += "（原速）"
				}
			} else if bpm >= m.targetBpm() && r.Overall() >= set.LadderScore {
				msg += "  ✓ 已达原速"
			}
		}
	}
	m.status = msg
}

func (m *scoreModel) beatGlyph() string {
	if m.beatUnit() == 8 {
		return "♪"
	}
	return "♩"
}

// accompanyWait plays, in wait mode, the other hand and the teacher for a
// completed step.
func (m *scoreModel) accompanyWait(from, to int, nanos int64) {
	l := m.loaded
	if l == nil {
		return
	}
	mix := m.a.Settings.Peek().Mix()
	for _, n := range practice.WaitAccompaniment(l.Score, m.hands(), m.region(), from, to, m.msPerWhole()) {
		vel, ok := mix.Velocity(n.Channel, 80)
		if !ok {
			continue
		}
		on := nanos + int64(n.DelayMs*1e6)
		off := on + int64(n.DurationMs*gate*1e6)
		m.a.Note(n.Midi, vel, on, off)
		if m.rec != nil {
			m.rec.On(on, n.Midi, vel, n.Channel)
			m.rec.Off(off, n.Midi, n.Channel)
		}
	}
}

func (m *scoreModel) onFollow(r practice.FollowEvent, midi int, nanos int64) {
	f := m.follower
	if f == nil {
		return
	}
	played := midi >= 0
	switch r.Kind {
	case practice.Partial:
		if played {
			m.mark(r.Step, []int{midi}, markCorrect)
		}
		if m.scorer != nil {
			m.scorer.Hit(nil)
		}
		m.wrongKey = -1
	case practice.Advanced:
		if played {
			m.mark(r.From, []int{midi}, markCorrect)
			if m.scorer != nil {
				m.scorer.Hit(nil)
			}
		}
		to := r.To
		if r.Wrapped {
			to = -1
		}
		m.accompanyWait(r.From, to, nanos)
		m.cursor = r.To
		if m.rec != nil {
			m.rec.Cursor(nanos, r.To)
		}
		if r.Wrapped {
			m.finishPass(false, nanos)
			m.newWaitPass()
			m.clearMarks()
			lo := 0
			if rg := m.region(); rg != nil {
				lo = rg.Lo
			}
			m.status += fmt.Sprintf("\n从第 %d 小节再来一遍", lo+1)
		} else if played {
			m.status = ""
		}
		m.wrongKey = -1
	case practice.Wrong:
		m.mark(r.Step, keys(f.Expected(r.Step)), markWrong)
		m.tag(r.Step, "wrong", "✗"+m.label(r.Midi))
		if m.scorer != nil {
			m.scorer.Wrong(r.Step)
		}
		m.wrongKey = r.Midi
		m.status = fmt.Sprintf("错音 %s，应弹 %s", m.label(r.Midi), m.labels(f.Remaining()))
	case practice.Finished:
		if played {
			m.mark(r.From, []int{midi}, markCorrect)
			if m.scorer != nil {
				m.scorer.Hit(nil)
			}
		}
		m.accompanyWait(r.From, -1, nanos)
		m.finishPass(false, nanos)
		m.wrongKey = -1
	}
	m.previewRobot()
	m.bump()
}

func (m *scoreModel) skip() {
	f := m.follower
	if f == nil {
		return
	}
	if !f.Finished && m.scorer != nil {
		m.scorer.Missed(f.Position, len(f.Remaining()))
	}
	m.onFollow(f.Skip(), -1, hostclock.Now())
}

func (m *scoreModel) hardSpot() {
	rec := m.record().Attempts
	var same, all [][]int
	for _, a := range rec {
		all = append(all, a.Result.MeasureErrors)
		if a.Hands == m.hands() {
			same = append(same, a.Result.MeasureErrors)
		}
	}
	if len(same) == 0 {
		same = all
	}
	h := practice.HardestMeasure(same, 5)
	if h < 0 {
		m.status = "最近几遍没有错音和漏弹，换个地方练吧"
		m.bump()
		return
	}
	m.nextStatus = fmt.Sprintf("练难点：最近几遍第 %d 小节错得最多，已设成循环", h+1)
	m.loopLo, m.loopHi = h, h
	if m.loopOn {
		m.rebuild()
	} else {
		m.setLoopOn(true)
	}
}

// Measure clicks: in wait mode a click jumps there; in the tempo modes it
// loops that measure. A long press (or shift-click) loops it, or widens the
// loop to it.
func (m *scoreModel) measureTap(raw int) {
	if m.busy() || m.loaded == nil {
		return
	}
	n := m.measures()
	x := min(max(0, n-1), max(0, raw))
	if m.mode == practice.Wait {
		m.nextStatus = fmt.Sprintf("已跳到第 %d 小节", x+1)
		m.jump = x
		if m.loopOn && (x < m.loopLo || x > m.loopHi) {
			m.loopOn = false
		}
		m.rebuild()
	} else if n > 1 {
		if m.loopOn && m.loopLo == x && m.loopHi == x {
			m.nextStatus = "已取消小节循环"
			m.setLoopOn(false)
		} else {
			m.nextStatus = fmt.Sprintf("已设为第 %d 小节循环", x+1)
			m.loopLo, m.loopHi = x, x
			if m.loopOn {
				m.rebuild()
			} else {
				m.setLoopOn(true)
			}
		}
	}
}

func (m *scoreModel) measureLongPress(raw int) {
	if m.busy() || m.loaded == nil || m.measures() <= 1 {
		return
	}
	x := min(m.measures()-1, max(0, raw))
	m.jump = -1
	if !m.loopOn {
		m.nextStatus = fmt.Sprintf("已循环第 %d 小节（长按或 Shift 点其他小节可扩展范围）", x+1)
		m.loopLo, m.loopHi = x, x
		m.setLoopOn(true)
	} else {
		lo, hi := min(m.loopLo, x), max(m.loopHi, x)
		m.nextStatus = fmt.Sprintf("循环范围：第 %d–%d 小节", lo+1, hi+1)
		if lo == m.loopLo && hi == m.loopHi {
			m.rebuild()
		} else {
			m.setLoop(lo, hi)
		}
	}
}

func (m *scoreModel) pickMeasure(x int) {
	if m.busy() {
		return
	}
	m.loopLo, m.loopHi = x, x
	if m.loopOn {
		m.rebuild()
	} else {
		m.setLoopOn(true)
	}
}

// Activities.

// setActivity switches what runs; stopping silences the app's notes and
// the metronome.
func (m *scoreModel) setActivity(a activity, events ...practice.RecEvent) {
	if m.act == demo && a != demo && m.robot != nil {
		// However the demo ends, the hands go back to its start.
		m.robot.Seek(m.demoFrom)
	}
	m.act = a
	m.frame = nil
	switch a {
	case idle:
		m.a.Engine.StopMetronome()
		m.a.StopAll()
		m.countIn = 0
		m.hold = nil
		m.playing = map[int]bool{}
	case running:
		m.passedNow = false
		if m.mode == practice.Elastic {
			m.frame = m.runElastic()
		} else {
			m.frame = m.runTempo()
		}
	case demo:
		m.frame = m.runDemo()
	case replay:
		m.frame = m.runReplay(events)
	}
	if m.frame != nil && m.stopTick == nil {
		m.stopTick = m.a.every(8*time.Millisecond, func() bool {
			if m.tick() {
				return true
			}
			m.stopTick = nil
			return false
		})
	}
	m.bump()
}

// tick runs the activity's frame; false lets the frame loop stop.
func (m *scoreModel) tick() bool {
	if m.frame == nil {
		return false
	}
	m.frame(hostclock.Now())
	return m.frame != nil
}

func (m *scoreModel) passOver(nanos int64) {
	m.finishPass(m.mode == practice.Tempo, nanos)
	if m.region() != nil {
		m.setActivity(running)
	} else {
		m.setActivity(idle)
	}
}

func (m *scoreModel) playAt(n practice.PlayNote, vel int, on, off int64) {
	m.a.Note(n.Midi, vel, on, off)
	if m.rec != nil {
		m.rec.On(on, n.Midi, vel, n.Channel)
		m.rec.Off(off, n.Midi, n.Channel)
	}
}

func autoChannels() []practice.Channel {
	return []practice.Channel{practice.OtherHand, practice.TeacherPart}
}

func (m *scoreModel) firstStep() {
	steps := m.loaded.Score.StepsIn(m.region())
	if len(steps) > 0 {
		m.cursor = steps[0].Index
	}
}

func (m *scoreModel) runElastic() func(int64) bool {
	l := m.loaded
	if l == nil {
		return nil
	}
	sc, set, mpw := l.Score, m.a.Settings.Peek(), m.msPerWhole()
	tol := set.Tolerance
	m.clearMarks()
	m.hold = nil
	if set.CheckDuration {
		m.hold = practice.NewHoldChecker(sc, m.hands(), m.region(), mpw)
	}
	ef := practice.NewElasticFollower(sc, m.hands(), m.region(), mpw, tol.Ms())
	m.elastic, m.tempo = ef, nil
	m.scorer = practice.NewPassScorer(sc, m.hands(), m.region(), true, tol.FullCreditMs(), tol.Ms())
	start := hostclock.Now()
	m.rec = practice.NewRecorder(start)
	queue := practice.NewNoteQueue(practice.PlayNotes(sc, m.hands(), m.region(), autoChannels()...))
	last := start
	announced := false
	m.firstStep()
	m.rec.Cursor(start, m.cursor)
	m.status = "弹性跟弹中…"
	mix := set.Mix()
	return func(now int64) bool {
		dt := min(0.25, max(0, float64(now-last)/1e6/mpw))
		last = now
		events := ef.AdvanceBy(dt)
		for _, n := range queue.Due(ef.VirtualElapsed) {
			if vel, ok := mix.Velocity(n.Channel, 80); ok {
				m.playAt(n, vel, now, now+int64(n.Duration*mpw*gate*1e6))
			}
		}
		for _, e := range events {
			if e.Kind == practice.Moved {
				m.cursor = e.Step
				if m.rec != nil {
					m.rec.Cursor(now, e.Step)
				}
			}
		}
		if ef.Stalled() {
			if !announced && m.wrongKey < 0 {
				m.status = "等待你弹出当前音…"
				announced = true
			}
		} else {
			announced = false
		}
		m.bump()
		if ef.Finished() {
			m.passOver(now)
			return false
		}
		return true
	}
}

// runTempo: the metronome's clock drives the cursor and the accompaniment.
func (m *scoreModel) runTempo() func(int64) bool {
	l := m.loaded
	if l == nil {
		return nil
	}
	sc, set, mpw := l.Score, m.a.Settings.Peek(), m.msPerWhole()
	tol := set.Tolerance
	eng := m.a.Engine
	m.clearMarks()
	m.hold = nil
	if set.CheckDuration {
		m.hold = practice.NewHoldChecker(sc, m.hands(), m.region(), mpw)
	}
	tf := practice.NewTempoFollower(sc, m.hands(), m.region(), mpw, tol.Ms())
	m.tempo, m.elastic = tf, nil
	m.scorer = practice.NewPassScorer(sc, m.hands(), m.region(), true, tol.FullCreditMs(), tol.Ms())
	m.rec = nil
	count := sc.BeatsIn(sc.FirstMeasure(m.region()))
	downbeats := sc.Downbeats(m.region())
	queue := practice.NewNoteQueue(practice.PlayNotes(sc, m.hands(), m.region(), autoChannels()...))
	eng.StartMetronome(float64(m.bpm()), count, true, func(b int64) bool {
		if b < int64(count) {
			return b == 0
		}
		return downbeats[b-int64(count)]
	})
	unit := float64(sc.BeatUnit())
	beatOf := func(whole float64) float64 { return float64(count) + whole*unit }
	mix := set.Mix()
	m.firstStep()
	return func(now int64) bool {
		pos, ok := eng.BeatAt(now)
		if !ok {
			return true
		}
		if m.rec == nil {
			st, ok := eng.HostAtBeat(float64(count))
			if !ok {
				st = now
			}
			m.rec = practice.NewRecorder(st)
		}
		beats := pos - float64(count)
		elapsed := beats / unit
		for _, n := range queue.Due(elapsed + lookaheadMs/mpw) {
			vel, ok := mix.Velocity(n.Channel, 80)
			if !ok {
				continue
			}
			on, ok1 := eng.HostAtBeat(beatOf(n.Time))
			off, ok2 := eng.HostAtBeat(beatOf(n.Time + n.Duration*gate))
			if ok1 && ok2 {
				m.playAt(n, vel, on, off)
			}
		}
		if beats < 0 {
			c := max(1, int(math.Ceil(-beats)))
			if c != m.countIn {
				m.countIn = c
				m.bump()
			}
			return true
		}
		m.countIn = 0
		for _, e := range tf.AdvanceTo(elapsed) {
			switch e.Kind {
			case practice.Moved:
				m.cursor = e.Step
				m.rec.Cursor(now, e.Step)
			case practice.Missed:
				ks := keys(e.Midis)
				m.mark(e.Step, ks, markMissed)
				lb := ""
				for _, k := range ks {
					lb += m.label(k)
				}
				m.tag(e.Step, "missed", "漏弹"+lb)
				if m.scorer != nil {
					m.scorer.Missed(e.Step, len(ks))
				}
			}
		}
		m.bump()
		if tf.Finished() {
			eng.StopMetronome()
			m.passOver(now)
			return false
		}
		return true
	}
}

// runDemo plays the region at the current tempo: the chosen hands at full
// volume, the rest at their mix.
func (m *scoreModel) runDemo() func(int64) bool {
	l := m.loaded
	if l == nil {
		return nil
	}
	sc, mix, mpw := l.Score, m.a.Settings.Peek().Mix(), m.msPerWhole()
	all := practice.PlayNotes(sc, m.hands(), m.region(), practice.Student, practice.OtherHand, practice.TeacherPart)
	queue := practice.NewNoteQueue(all)
	steps := sc.StepsIn(m.region())
	lo, hi := sc.Span(m.region())
	length := hi - lo
	t0 := hostclock.Now() + 300_000_000
	at := func(whole float64) int64 { return t0 + int64(whole*mpw*1e6) }
	m.clearMarks()
	m.status = fmt.Sprintf("示范中（每分钟 %d 拍）", m.bpm())
	m.demoFrom = lo
	if m.robot != nil {
		m.robot.Play(lo, mpw, float64(t0-hostclock.Now())/1e6)
	}
	return func(now int64) bool {
		elapsed := float64(now-t0) / 1e6 / mpw
		for _, n := range queue.Due(elapsed + lookaheadMs/mpw) {
			if vel, ok := mix.Velocity(n.Channel, 80); ok {
				m.a.Note(n.Midi, vel, at(n.Time), at(n.Time+n.Duration*gate))
			}
		}
		for i := len(steps) - 1; i >= 0; i-- {
			if steps[i].Time-lo <= elapsed {
				m.cursor = steps[i].Index
				break
			}
		}
		lit := map[int]bool{}
		for _, n := range all {
			if n.Channel != practice.TeacherPart && elapsed >= n.Time && elapsed < n.Time+n.Duration*gate {
				lit[n.Midi] = true
			}
		}
		m.playing = lit
		m.bump()
		if elapsed*mpw > length*mpw+400 {
			m.playing = map[int]bool{}
			m.nextStatus = "示范结束"
			m.rebuild()
			return false
		}
		return true
	}
}

// runReplay plays a recorded pass, with the cursor where it was.
func (m *scoreModel) runReplay(events []practice.RecEvent) func(int64) bool {
	if len(events) == 0 {
		return nil
	}
	var notes, cursors []practice.RecEvent
	for _, e := range events {
		if e.Kind == practice.RecCursor {
			cursors = append(cursors, e)
		} else {
			notes = append(notes, e)
		}
	}
	// Pair note-ons with their offs: the app schedules whole notes.
	type held struct {
		on  practice.RecEvent
		end int64
	}
	var paired []held
	open := map[[2]int]int{}
	var dur int64
	for _, e := range notes {
		k := [2]int{e.Midi, int(e.Channel)}
		if e.Kind == practice.RecOn {
			if i, ok := open[k]; ok {
				paired[i].end = e.TimeMs
			}
			open[k] = len(paired)
			paired = append(paired, held{on: e, end: -1})
		} else if i, ok := open[k]; ok {
			paired[i].end = e.TimeMs
			delete(open, k)
		}
		dur = max(dur, e.TimeMs)
	}
	for i := range paired {
		if paired[i].end < 0 {
			paired[i].end = dur
		}
	}
	mix := m.a.Settings.Peek().Mix()
	t0 := hostclock.Now() + 300_000_000
	next, nextCursor := 0, 0
	m.clearMarks()
	m.status = "回放中"
	return func(now int64) bool {
		ms := (now - t0) / 1_000_000
		for next < len(paired) && paired[next].on.TimeMs <= ms+int64(lookaheadMs) {
			p := paired[next]
			next++
			vel := p.on.Velocity
			if p.on.Channel != practice.Student {
				v, ok := mix.Velocity(p.on.Channel, p.on.Velocity)
				if !ok {
					continue
				}
				vel = v
			}
			m.a.Note(p.on.Midi, vel, t0+p.on.TimeMs*1_000_000, t0+p.end*1_000_000)
		}
		for nextCursor < len(cursors) && cursors[nextCursor].TimeMs <= ms {
			m.cursor = cursors[nextCursor].Step
			nextCursor++
		}
		lit := map[int]bool{}
		for _, p := range paired {
			if p.on.Channel == practice.Student && p.on.TimeMs <= ms && ms < p.end {
				lit[p.on.Midi] = true
			}
		}
		m.playing = lit
		m.bump()
		if next >= len(paired) && nextCursor >= len(cursors) && ms > dur+500 {
			m.playing = map[int]bool{}
			m.nextStatus = "回放结束"
			m.rebuild()
			return false
		}
		return true
	}
}

// Input.

func (m *scoreModel) on(e input.Event) {
	l := m.loaded
	if l == nil || m.act == demo || m.act == replay || m.a.Page.Peek() != PageScore {
		return
	}
	set := m.a.Settings.Peek()
	switch e.Kind {
	case input.NoteOff:
		if m.rec != nil {
			m.rec.Off(e.Time, e.Midi, practice.Student)
		}
		if m.act == running && m.mode != practice.Wait && m.hold != nil {
			if early, ok := m.hold.OnNoteOff(e.Midi, float64(e.Time)/1e6); ok {
				m.status = "长音松早了 " + m.label(early.Midi)
				m.bump()
			}
		}
		return
	case input.Pedal:
		return
	}
	if m.mode != practice.Wait {
		if m.act != running {
			return
		}
		var r practice.TempoEvent
		var ok bool
		if m.mode == practice.Tempo {
			tf := m.tempo
			if tf == nil {
				return
			}
			count := l.Score.BeatsIn(l.Score.FirstMeasure(m.region()))
			pos, ok2 := m.a.Engine.BeatAt(e.Time)
			if !ok2 {
				return
			}
			beats := pos - float64(count)
			if beats < -0.5 {
				return
			}
			if m.rec != nil {
				m.rec.On(e.Time, e.Midi, e.Velocity, practice.Student)
			}
			r, ok = tf.OnNoteOn(e.Midi, beats/float64(l.Score.BeatUnit()))
		} else {
			ef := m.elastic
			if ef == nil {
				return
			}
			if m.rec != nil {
				m.rec.On(e.Time, e.Midi, e.Velocity, practice.Student)
			}
			r, ok = ef.OnNoteOn(e.Midi)
		}
		if !ok {
			return
		}
		switch r.Kind {
		case practice.Hit:
			m.mark(r.Step, []int{r.Midi}, markCorrect)
			dev := r.DeviationMs
			if m.scorer != nil {
				m.scorer.Hit(&dev)
			}
			if m.hold != nil {
				m.hold.OnNoteOn(r.Step, r.Midi, float64(e.Time)/1e6)
			}
			m.wrongKey = -1
			switch {
			case math.Abs(dev) <= set.Tolerance.FullCreditMs():
				m.status = m.label(r.Midi) + " 准"
			case dev < 0:
				m.status = fmt.Sprintf("%s 快 %d ms", m.label(r.Midi), int(math.Round(-dev)))
			default:
				m.status = fmt.Sprintf("%s 慢 %d ms", m.label(r.Midi), int(math.Round(dev)))
			}
		case practice.WrongKey:
			m.tag(r.Step, "wrong", "✗"+m.label(r.Midi))
			if m.scorer != nil {
				m.scorer.Wrong(r.Step)
			}
			m.wrongKey = r.Midi
			m.status = "错音 " + m.label(r.Midi)
		}
		m.bump()
		return
	}
	f := m.follower
	if f == nil {
		return
	}
	if m.rec == nil && !f.Finished {
		m.rec = practice.NewRecorder(e.Time - 300_000_000)
		m.rec.Cursor(e.Time-300_000_000, f.Position)
	}
	if m.rec != nil {
		m.rec.On(e.Time, e.Midi, e.Velocity, practice.Student)
	}
	m.onFollow(f.OnNoteOn(e.Midi), e.Midi, e.Time)
}

// View helpers.

// measureNow is the measure of the wait-mode cursor.
func (m *scoreModel) measureNow() (int, bool) {
	f, l := m.follower, m.loaded
	if l != nil && m.act != idle && m.cursor >= 0 && m.cursor < len(l.Score.Steps) {
		return l.Score.Steps[m.cursor].Measure, true
	}
	if m.mode != practice.Wait || f == nil || l == nil {
		return 0, false
	}
	if f.Position >= 0 && f.Position < len(l.Score.Steps) {
		return l.Score.Steps[f.Position].Measure, true
	}
	if f.Finished && len(l.Score.Steps) > 0 {
		return l.Score.Steps[len(l.Score.Steps)-1].Measure, true
	}
	return 0, false
}

// expected is the keys the cursor waits on, for the key hints.
func (m *scoreModel) expected() map[int]bool {
	f := m.follower
	if m.mode != practice.Wait || m.act != idle || f == nil || f.Finished {
		return nil
	}
	return f.Remaining()
}

// noteColors maps the marks onto printed notes.
func (m *scoreModel) noteColors() map[engrave.NoteKey]s.Color {
	out := map[engrave.NoteKey]s.Color{}
	l := m.loaded
	if l == nil {
		return out
	}
	for step, mm := range m.marks {
		if step < 0 || step >= len(l.Score.Steps) {
			continue
		}
		st := l.Score.Steps[step]
		for midi, k := range mm {
			c := cCorrect
			switch k {
			case markWrong:
				c = cWrong
			case markMissed:
				c = cMissed
			}
			out[engrave.NoteKey{Measure: st.Measure, Tick: engrave.Tick(st.Offset), Midi: midi}] = c
		}
	}
	return out
}

// stepPlace is where step is printed: its measure and onset tick.
func (m *scoreModel) stepPlace(step int) (int, int, bool) {
	l := m.loaded
	if l == nil || step < 0 || step >= len(l.Score.Steps) {
		return 0, 0, false
	}
	st := l.Score.Steps[step]
	return st.Measure, engrave.Tick(st.Offset), true
}
