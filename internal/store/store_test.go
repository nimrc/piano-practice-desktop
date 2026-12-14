package store

import (
	"testing"
	"time"

	"github.com/nimrc/piano-practice-desktop/internal/course"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	now := time.Date(2026, 12, 14, 20, 0, 0, 0, time.Local)
	day := func(d int) int64 { return now.AddDate(0, 0, -d).UnixMilli() }
	rec := []practice.RecEvent{{TimeMs: 0, Kind: practice.RecOn, Midi: 60}, {TimeMs: 90_000, Kind: practice.RecOff, Midi: 60}}
	for i := range 12 {
		s.AddAttempt("beyer:beyer-001", course.Attempt{At: day(0), TempoMode: true, Hands: score.BothHands, Percent: 100, Bpm: 80,
			Result: practice.PassResult{Expected: 10, Hits: 10, Pitch: 100}, Recording: rec[:1+i%2]})
	}
	s.AddAttempt("builtin:twinkle.musicxml", course.Attempt{At: day(1), Result: practice.PassResult{Hits: 5}})
	s.AddAttempt("builtin:twinkle.musicxml", course.Attempt{At: day(3), Result: practice.PassResult{Hits: 1}})
	s.SetTempoPercent("beyer:beyer-001", 75)
	s.SaveCourse("beyer", course.State{LearnedThrough: 4, LastOpened: "beyer-005"})
	s.SetLastOpened("beyer:beyer-005")
	st := s.Settings()
	st.ScoreZoom = 120
	s.SaveSettings(st)

	r := New(dir) // fresh read from disk
	p := r.Piece("beyer:beyer-001")
	if len(p.Attempts) != 12 || *p.TempoPercent != 75 || p.Attempts[1].Recording != nil || p.Attempts[11].Recording == nil {
		t.Errorf("record %d %v", len(p.Attempts), p.TempoPercent)
	}
	if c := r.Course("beyer"); c.LearnedThrough != 4 || c.LastOpened != "beyer-005" {
		t.Errorf("course %+v", c)
	}
	if r.Course("thompson1").LearnedThrough != -1 || r.LastOpened() != "beyer:beyer-005" || r.Settings().ScoreZoom != 120 {
		t.Error("defaults / session / settings")
	}
	stats := r.Stats(now)
	if stats.TodayAttempts != 12 || stats.StreakDays != 2 || stats.TotalDays != 3 || stats.TotalHits != 126 {
		t.Errorf("stats %+v", stats)
	}
	// 5 kept recordings of 90 s, 7 passes at the 15 s floor: 9.25 min, rounded up.
	if stats.TodayMinutes != 10 {
		t.Errorf("minutes %d", stats.TodayMinutes)
	}
}

func TestImports(t *testing.T) {
	s := New(t.TempDir())
	a := s.ImportScore("A", "<score-partwise/>", 0)
	s.ImportScore("A again", "<score-partwise/>", 90)
	b := s.ImportScore("B", "<score-partwise>b</score-partwise>", 0)
	if l := s.Imports(); len(l) != 2 {
		t.Errorf("imports %+v", l)
	}
	if x, ok := s.ImportedXML(a.Key); !ok || x != "<score-partwise/>" {
		t.Error("xml")
	}
	s.RenameImport(a.Key, "Renamed")
	s.DeleteImport(b.Key)
	l := New(s.dir).Imports()
	if len(l) != 1 || l[0].Name != "Renamed" || l[0].QuarterBpm != 90 {
		t.Errorf("after edits %+v", l)
	}
	if _, ok := s.ImportedXML("import:../x"); ok {
		t.Error("path escape")
	}
}
