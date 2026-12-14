package practice

import (
	"slices"

	"github.com/nimrc/piano-practice-desktop/internal/score"
)

// Channel is who a note the app plays belongs to; each has its own volume.
type Channel int

const (
	Student Channel = iota
	OtherHand
	TeacherPart
)

// Mix is the volume (0–1) per channel; 0 is muted.
type Mix struct{ Student, OtherHand, Teacher float64 }

func (m Mix) Volume(c Channel) float64 {
	switch c {
	case OtherHand:
		return m.OtherHand
	case TeacherPart:
		return m.Teacher
	}
	return m.Student
}

// Velocity is base scaled by the channel's volume; ok is false when muted.
func (m Mix) Velocity(c Channel, base int) (int, bool) {
	v := m.Volume(c)
	if v <= 0 {
		return 0, false
	}
	return min(127, max(1, int(float64(base)*v))), true
}

// PlayNote is a note the app plays; times in whole notes from the region start.
type PlayNote struct {
	Time     float64
	Midi     int
	Duration float64
	Channel  Channel
	Step     int
}

func ChannelOf(h score.Hand, hands score.HandSelection) Channel {
	if h == score.Teacher {
		return TeacherPart
	}
	if hands.Includes(h) {
		return Student
	}
	return OtherHand
}

// GraceLength is how long a grace note sounds, in whole notes.
const GraceLength = 1.0 / 32

// PlayNotes is everything in region as timed notes, of the channels asked for.
func PlayNotes(s *score.Score, hands score.HandSelection, region *score.Measures, channels ...Channel) []PlayNote {
	start, _ := s.Span(region)
	var out []PlayNote
	for _, st := range s.StepsIn(region) {
		for _, n := range st.Notes {
			if n.TieContinuation {
				continue
			}
			c := ChannelOf(n.Hand, hands)
			if !slices.Contains(channels, c) {
				continue
			}
			if n.Grace {
				out = append(out, PlayNote{Time: max(0, st.Time-start-GraceLength), Midi: n.Midi, Duration: GraceLength, Channel: c, Step: st.Index})
				continue
			}
			out = append(out, PlayNote{Time: st.Time - start, Midi: n.Midi, Duration: n.Duration, Channel: c, Step: st.Index})
		}
	}
	return out
}

// NoteQueue hands out notes in time order for look-ahead scheduling.
type NoteQueue struct {
	sorted []PlayNote
	next   int
}

func NewNoteQueue(notes []PlayNote) *NoteQueue {
	s := slices.Clone(notes)
	slices.SortStableFunc(s, func(a, b PlayNote) int {
		switch {
		case a.Time < b.Time:
			return -1
		case a.Time > b.Time:
			return 1
		}
		return 0
	})
	return &NoteQueue{sorted: s}
}

func (q *NoteQueue) Done() bool { return q.next >= len(q.sorted) }

// Due returns the notes up to until not handed out before.
func (q *NoteQueue) Due(until float64) []PlayNote {
	from := q.next
	for q.next < len(q.sorted) && q.sorted[q.next].Time <= until+1e-9 {
		q.next++
	}
	return q.sorted[from:q.next]
}

// TimedNote is a note the app plays DelayMs after a step was completed.
type TimedNote struct {
	DelayMs    float64
	Midi       int
	DurationMs float64
	Channel    Channel
}

// WaitAccompaniment is 等待模式's accompaniment: when step from is done and
// the cursor moves to to (-1 at the end or when a loop wraps), the other
// hand's and teacher's notes of from sound at once, and those of steps the
// cursor skipped follow at the current tempo.
func WaitAccompaniment(s *score.Score, hands score.HandSelection, region *score.Measures, from, to int, msPerWhole float64) []TimedNote {
	start := s.Steps[from]
	var end float64
	if to > from {
		end = s.Steps[to].Time
	} else {
		_, end = s.Span(region)
	}
	var out []TimedNote
	for _, st := range s.Steps[from:] {
		if st.Index != from && st.Time >= end {
			break
		}
		for _, n := range st.Notes {
			if n.TieContinuation || n.Grace {
				continue
			}
			c := ChannelOf(n.Hand, hands)
			if c == Student {
				continue
			}
			out = append(out, TimedNote{DelayMs: (st.Time - start.Time) * msPerWhole, Midi: n.Midi, DurationMs: n.Duration * msPerWhole, Channel: c})
		}
	}
	return out
}
