package course

import (
	"fmt"
	"testing"

	"github.com/nimrc/piano-practice-desktop/content"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

func entries(t *testing.T, b Book) []Entry {
	data, err := content.FS.ReadFile("scores/" + b.ID + "/index.json")
	if err != nil {
		t.Fatal(err)
	}
	e := Parse(b.ID, data)
	if len(e) == 0 {
		t.Fatalf("%s: no entries", b.ID)
	}
	return e
}

func TestIndexes(t *testing.T) {
	if n := len(entries(t, Beyer)); n != 200 {
		t.Errorf("Beyer has %d entries, want 200", n)
	}
	if n := len(entries(t, Thompson1)); n != 29 {
		t.Errorf("Thompson 1 has %d entries, want 29", n)
	}
}

// Every shipped entry parses, has its index's time signature and teacher
// part, keeps its notes on the keyboard, and plays through in 等待模式.
func TestEveryEntryLoadsAndFollows(t *testing.T) {
	for _, b := range Books {
		for _, e := range entries(t, b) {
			data, err := content.FS.ReadFile("scores/" + e.File)
			if err != nil {
				t.Errorf("%s: %v", e.StoreKey(), err)
				continue
			}
			text, err := score.Decode(data)
			if err != nil {
				t.Errorf("%s: %v", e.StoreKey(), err)
				continue
			}
			l, err := score.Load(text)
			if err != nil {
				t.Errorf("%s: %v", e.StoreKey(), err)
				continue
			}
			sc := l.Score
			if h, ok := e.StudentHand(); ok {
				sc = sc.WithStudentHand(h)
			}
			if got := fmt.Sprintf("%d/%d", sc.Signatures[0].Beats, sc.Signatures[0].BeatType); got != e.Time {
				t.Errorf("%s: time %s, index says %s", e.StoreKey(), got, e.Time)
			}
			if sc.HasTeacher() != e.TeacherPart {
				t.Errorf("%s: teacher notes %v, index says %v", e.StoreKey(), sc.HasTeacher(), e.TeacherPart)
			}
			student := 0
			for _, st := range sc.Steps {
				for _, n := range st.Notes {
					if n.Hand == score.Teacher {
						continue
					}
					student++
					if n.Midi < 21 || n.Midi > 108 {
						t.Errorf("%s: midi %d", e.StoreKey(), n.Midi)
					}
				}
			}
			if student == 0 {
				t.Errorf("%s: no student notes", e.StoreKey())
			}
			f := practice.NewWaitFollower(sc, score.BothHands, nil)
			for guard := 0; !f.Finished; guard++ {
				rem := f.Remaining()
				if guard > 100000 || len(rem) == 0 {
					t.Errorf("%s does not play through", e.StoreKey())
					break
				}
				for m := range rem {
					if ev := f.OnNoteOn(m); ev.Kind == practice.Wrong {
						t.Errorf("%s: expected key judged wrong", e.StoreKey())
					}
					break
				}
			}
		}
	}
}

// 慢速 is quarter note 60; 原速 is each piece's own tempo, which stays as written.
func TestTempoRule(t *testing.T) {
	var virginia Entry
	for _, e := range entries(t, Thompson1) {
		if e.Label == "把我带回弗吉尼故乡" {
			virginia = e
		}
	}
	if virginia.BPM != 80 {
		t.Fatalf("《把我带回弗吉尼故乡》 is ♩=%d, want 80", virginia.BPM)
	}
	s := practice.NewTempoScale(virginia.TargetBpm(), virginia.BeatUnit(), 0)
	if s.Target != 80 || s.Slow != 60 {
		t.Errorf("Virginia scale: target %d slow %d", s.Target, s.Slow)
	}
	for _, e := range entries(t, Beyer) {
		s := practice.NewTempoScale(e.TargetBpm(), e.BeatUnit(), 0)
		if s.Target != e.BPM*e.BeatUnit()/4 {
			t.Errorf("%s: target %d", e.StoreKey(), s.Target)
		}
		// 慢速 is quarter 60 in the piece's beat unit (eighth 120 in 6/8), unless the piece is slower.
		if want := min(60*e.BeatUnit()/4, s.Target); s.Slow != want {
			t.Errorf("%s: slow %d, want %d", e.StoreKey(), s.Slow, want)
		}
	}
}

func TestGroups(t *testing.T) {
	g := Groups(entries(t, Beyer))
	if g[0].Title() != "预备练习" || g[len(g)-1].Title() != "音阶练习" {
		t.Errorf("first %q last %q", g[0].Title(), g[len(g)-1].Title())
	}
	if g[1].Title() != "第 1 条" || len(g[1].Members) < 2 {
		t.Errorf("second group %q of %d", g[1].Title(), len(g[1].Members))
	}
}

func TestProgress(t *testing.T) {
	c := DefaultCriteria()
	rhythm := 95
	pass := Attempt{TempoMode: true, Hands: score.BothHands, Percent: 100, Bpm: 88, Result: practice.PassResult{Pitch: 95, Rhythm: &rhythm}}
	slow := pass
	slow.Percent, slow.Bpm = 68, 60
	if p := ProgressOf(0, Record{Attempts: []Attempt{slow}}, State{LearnedThrough: -1}, c, 88); p.Status != Practicing || p.MissingLine() != "还差：原速（最快 ♩ = 60 / 88）" {
		t.Errorf("slow pass: %v %q", p.Status, p.MissingLine())
	}
	if p := ProgressOf(0, Record{Attempts: []Attempt{slow, pass}}, State{LearnedThrough: -1}, c, 88); p.Status != Passed || p.ResultLine() != "过关 95 分 · 原速" {
		t.Errorf("full pass: %v %q", p.Status, p.ResultLine())
	}
	if p := ProgressOf(3, Record{}, State{LearnedThrough: 5}, c, 88); p.Status != Passed || !p.Manual {
		t.Errorf("learned through: %+v", p)
	}
}
