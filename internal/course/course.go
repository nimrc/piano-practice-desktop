// Package course holds the course books' indexes and the progress through them.
package course

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nimrc/piano-practice-desktop/internal/practice"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

// Book is a course book; its index.json and scores are in scores/<ID>/.
type Book struct {
	ID    string
	Zh    string
	Title string
	Unit  string
}

var (
	Beyer     = Book{"beyer", "拜厄", "拜厄钢琴基本教程 Op.101", "条练习"}
	Thompson1 = Book{"thompson1", "小汤1", "约翰·汤普森简易钢琴教程 第一册", "首曲子"}
	Books     = []Book{Beyer, Thompson1}
)

func BookByID(id string) (Book, bool) {
	for _, b := range Books {
		if b.ID == id {
			return b, true
		}
	}
	return Book{}, false
}

// Entry is one row of a book's index.json. Number is the printed number
// (nil when none); BPM is per quarter, the piece's own tempo (原速).
type Entry struct {
	Book        string `json:"-"`
	ID          string `json:"id"`
	Number      *int   `json:"number"`
	Label       string `json:"label"`
	File        string `json:"file"`
	Key         string `json:"key"`
	Time        string `json:"time"`
	BPM         int    `json:"bpm"`
	TeacherPart bool   `json:"teacherPart"`
	Focus       string `json:"focus"`
	Source      string `json:"source"`
	License     string `json:"license"`
	// Hand is "left" / "right" for a piece for one hand on one staff.
	Hand  string `json:"hand"`
	Title string `json:"title"`
	Group string `json:"group"`
}

func (e Entry) StoreKey() string { return e.Book + ":" + e.ID }

// BeatUnit is the time signature's beat unit (4, or 8 in 6/8).
func (e Entry) BeatUnit() int {
	_, unit, ok := strings.Cut(e.Time, "/")
	if !ok {
		return 4
	}
	var u int
	fmt.Sscan(unit, &u)
	if u <= 0 {
		return 4
	}
	return u
}

// TargetBpm is 原速 in beats of the time signature's unit.
func (e Entry) TargetBpm() int { return e.BPM * e.BeatUnit() / 4 }

// StudentHand is the hand of a one-hand piece; ok is false otherwise.
func (e Entry) StudentHand() (score.Hand, bool) {
	switch e.Hand {
	case "left":
		return score.Left, true
	case "right":
		return score.Right, true
	}
	return 0, false
}

// Parse reads a book's index: a JSON array, or {"entries": [...]}. One
// malformed row rejects the whole index.
func Parse(bookID string, data []byte) []Entry {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		var o struct {
			Entries []json.RawMessage `json:"entries"`
		}
		if json.Unmarshal(data, &o) != nil {
			return nil
		}
		raw = o.Entries
	}
	var out []Entry
	for _, r := range raw {
		e := Entry{BPM: 80}
		if json.Unmarshal(r, &e) != nil || e.ID == "" || e.Label == "" || e.File == "" {
			return nil
		}
		e.Book = bookID
		out = append(out, e)
	}
	return out
}

type GroupKind int

const (
	Section GroupKind = iota
	Prep
	Numbered
	Scale
)

// Group is a heading of the course page and the entries under it.
type Group struct {
	Kind    GroupKind
	Number  int
	Name    string
	Members []int // indexes into the entries
}

// Headed: a lone numbered exercise needs no heading.
func (g Group) Headed() bool { return len(g.Members) > 1 || g.Kind != Numbered }

func (g Group) Title() string {
	switch g.Kind {
	case Section:
		return g.Name
	case Prep:
		return "预备练习"
	case Numbered:
		return fmt.Sprintf("第 %d 条", g.Number)
	}
	return "音阶练习"
}

// Groups are the headings: consecutive entries with one group share it;
// without one (Beyer), prep-* under 预备练习, a theme and its variations
// under 第 N 条, and every scale-* in one 音阶练习 at the end.
func Groups(entries []Entry) []Group {
	var out []Group
	var scales []int
	for i, e := range entries {
		kind := Numbered
		switch {
		case e.Group != "":
			kind = Section
		case strings.HasPrefix(e.ID, "scale-"):
			kind = Scale
		case strings.HasPrefix(e.ID, "prep-") || e.Number == nil:
			kind = Prep
		}
		if kind == Scale {
			scales = append(scales, i)
			continue
		}
		num := 0
		if kind == Numbered {
			num = *e.Number
		}
		if n := len(out); n > 0 && out[n-1].Kind == kind && out[n-1].Number == num && out[n-1].Name == e.Group {
			out[n-1].Members = append(out[n-1].Members, i)
		} else {
			out = append(out, Group{Kind: kind, Number: num, Name: e.Group, Members: []int{i}})
		}
	}
	if len(scales) > 0 {
		out = append(out, Group{Kind: Scale, Members: scales})
	}
	return out
}

// Criteria is 过关标准: what a full pass must reach.
type Criteria struct {
	RequireBothHands bool
	Percent          int
	Score            int
}

func DefaultCriteria() Criteria { return Criteria{RequireBothHands: true, Percent: 100, Score: 90} }

func (c Criteria) Passes(a Attempt) bool {
	return c.Counts(a) && a.Percent >= c.Percent && a.Result.Overall() >= c.Score
}

// Counts: 按速度, the whole piece, the right hands.
func (c Criteria) Counts(a Attempt) bool {
	return a.TempoMode && a.Loop == nil && (!c.RequireBothHands || a.Hands == score.BothHands)
}

// NeededBpm is the slowest bpm meeting Percent of target.
func (c Criteria) NeededBpm(target int) int { return (c.Percent*target + 99) / 100 }

// Attempt is one scored pass of a piece. Percent is the tempo in percent of
// 原速, rounded down; Loop nil for the whole piece.
type Attempt struct {
	At        int64
	TempoMode bool
	Hands     score.HandSelection
	Loop      *score.Measures
	Percent   int
	Bpm       int
	Result    practice.PassResult
	Recording []practice.RecEvent
}

// Record is everything saved for one piece.
type Record struct {
	TempoPercent *float64
	Attempts     []Attempt
}

// State is a book's state: entries up to LearnedThrough count as passed.
type State struct {
	LearnedThrough int
	LastOpened     string
}

type Status int

const (
	NotStarted Status = iota
	Practicing
	Passed
)

func (s Status) Zh() string { return [...]string{"未开始", "练习中", "已过关"}[s] }

// Glyph: shape first, colour second.
func (s Status) Glyph() string { return [...]string{"○", "◐", "✓"}[s] }

type MissingKind int

const (
	NoneMissing MissingKind = iota
	TempoRun
	BothHandsMissing
	TempoMissing
	ScoreMissing
)

type Missing struct {
	Kind            MissingKind
	Fastest, Needed int
	Best, Tempo     int
}

// Progress is one entry's progress.
type Progress struct {
	Status   Status
	Target   int
	Best     *Attempt
	Passing  *Attempt
	Practice *Attempt
	Missing  Missing
	Manual   bool
}

func (p Progress) tempoLabel(bpm int) string {
	if bpm >= p.Target {
		return "原速"
	}
	return fmt.Sprintf("♩ = %d", bpm)
}

func (p Progress) ResultLine() string {
	if p.Passing != nil {
		return fmt.Sprintf("过关 %d 分 · %s", p.Passing.Result.Overall(), p.tempoLabel(p.Passing.Bpm))
	}
	if p.Best != nil {
		return fmt.Sprintf("按速度最高 %d 分 · %s", p.Best.Result.Overall(), p.tempoLabel(p.Best.Bpm))
	}
	return ""
}

func (p Progress) PracticeLine() string {
	if p.Practice == nil {
		return ""
	}
	kind := "单手"
	switch {
	case !p.Practice.TempoMode:
		kind = "等待模式"
	case p.Practice.Loop != nil:
		kind = "分段练习"
	}
	return fmt.Sprintf("%s最高 %d 分", kind, p.Practice.Result.Overall())
}

func (p Progress) MissingLine() string {
	m := p.Missing
	switch m.Kind {
	case TempoRun:
		return "还差：按速度模式完整弹一遍"
	case BothHandsMissing:
		return "还差：双手"
	case TempoMissing:
		if m.Needed == p.Target {
			return fmt.Sprintf("还差：原速（最快 ♩ = %d / %d）", m.Fastest, p.Target)
		}
		return fmt.Sprintf("还差：速度 ♩ = %d（最快 ♩ = %d）", m.Needed, m.Fastest)
	case ScoreMissing:
		t := fmt.Sprintf("♩ = %d 以上", m.Tempo)
		if m.Tempo == p.Target {
			t = "原速"
		}
		return fmt.Sprintf("还差：%d 分（%s最高 %d）", m.Needed, t, m.Best)
	}
	return ""
}

func better(a, b *Attempt) bool {
	if a.Result.Overall() != b.Result.Overall() {
		return a.Result.Overall() < b.Result.Overall()
	}
	return a.Bpm < b.Bpm
}

func maxAttempt(list []Attempt, keep func(Attempt) bool) *Attempt {
	var best *Attempt
	for i := range list {
		if !keep(list[i]) {
			continue
		}
		if best == nil || better(best, &list[i]) {
			best = &list[i]
		}
	}
	return best
}

// ProgressOf is entry index's progress.
func ProgressOf(index int, r Record, st State, c Criteria, target int) Progress {
	passing := maxAttempt(r.Attempts, c.Passes)
	manual := index <= st.LearnedThrough
	status := NotStarted
	switch {
	case passing != nil || manual:
		status = Passed
	case len(r.Attempts) > 0 || r.TempoPercent != nil:
		status = Practicing
	}
	p := Progress{Status: status, Target: target, Best: maxAttempt(r.Attempts, c.Counts), Passing: passing,
		Practice: maxAttempt(r.Attempts, func(a Attempt) bool { return !c.Counts(a) }), Manual: manual && passing == nil}
	if status == Practicing {
		var counting []Attempt
		for _, a := range r.Attempts {
			if c.Counts(a) {
				counting = append(counting, a)
			}
		}
		fastBest, fast := 0, false
		fastest := 0
		for _, a := range counting {
			fastest = max(fastest, a.Bpm)
			if a.Percent >= c.Percent {
				fast = true
				fastBest = max(fastBest, a.Result.Overall())
			}
		}
		switch {
		case fast:
			p.Missing = Missing{Kind: ScoreMissing, Needed: c.Score, Best: fastBest, Tempo: c.NeededBpm(target)}
		case len(counting) > 0:
			p.Missing = Missing{Kind: TempoMissing, Fastest: fastest, Needed: c.NeededBpm(target)}
		default:
			p.Missing = Missing{Kind: TempoRun}
			for _, a := range r.Attempts {
				if a.TempoMode && a.Loop == nil {
					p.Missing = Missing{Kind: BothHandsMissing}
					break
				}
			}
		}
	}
	return p
}

// Current is 继续上次: the entry last opened if not passed, else the first
// not passed after it (or from the start); -1 when all are passed.
func Current(entries []Entry, st State, progress func(int) Progress) int {
	if len(entries) == 0 {
		return -1
	}
	last := -1
	for i, e := range entries {
		if e.ID == st.LastOpened {
			last = i
			break
		}
	}
	if last >= 0 && progress(last).Status != Passed {
		return last
	}
	from := 0
	if last >= 0 {
		from = last + 1
	}
	for i := from; i < len(entries); i++ {
		if progress(i).Status != Passed {
			return i
		}
	}
	for i := 0; i < from; i++ {
		if progress(i).Status != Passed {
			return i
		}
	}
	return -1
}

// Review is the entry most in need of review: the lowest best counting
// score (-1 with none), then the oldest last attempt.
func Review(entries []Entry, recordOf func(Entry) Record, c Criteria) int {
	if len(entries) == 0 {
		return -1
	}
	best, bestScore, bestAt := 0, int(^uint(0)>>1), int64(^uint64(0)>>1)
	for i, e := range entries {
		r := recordOf(e)
		sc, at := -1, int64(0)
		for _, a := range r.Attempts {
			if c.Counts(a) {
				sc = max(sc, a.Result.Overall())
			}
			at = max(at, a.At)
		}
		if sc < bestScore || (sc == bestScore && at < bestAt) {
			best, bestScore, bestAt = i, sc, at
		}
	}
	return best
}
