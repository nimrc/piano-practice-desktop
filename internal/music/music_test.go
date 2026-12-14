package music

import (
	"slices"
	"testing"
)

func TestSpelling(t *testing.T) {
	if n := Parse("C4"); n.Midi() != 60 || n.Step() != 0 {
		t.Errorf("C4 = %d step %d", n.Midi(), n.Step())
	}
	if got := FromMidi(61, false).Label(Letter, true); got != "C♯4" {
		t.Errorf("61 sharp = %s", got)
	}
	if got := FromMidi(61, true).Label(Solfege, true); got != "♭re4" {
		t.Errorf("61 flat solfege = %s", got)
	}
	if got := FromMidi(59, false).Step(); got != -1 {
		t.Errorf("B3 step = %d", got)
	}
	if FloorDiv(-1, 12) != -1 || FloorMod(-1, 12) != 11 {
		t.Error("floor")
	}
}

func TestStaff(t *testing.T) {
	if got := LedgerSteps(0, Treble); !slices.Equal(got, []int{0}) {
		t.Errorf("middle C on treble ledgers %v", got)
	}
	if got := LedgerSteps(-3, Treble); !slices.Equal(got, []int{0, -2}) {
		t.Errorf("A3 on treble ledgers %v", got)
	}
	if got := Describe(0, Treble); got != "高音谱表 · 下加 1 线（中央 C）" {
		t.Errorf("describe C4 = %s", got)
	}
	if got := Describe(4, Treble); got != "高音谱表 · 第 2 线（高音 G 锚点）" {
		t.Errorf("describe G4 = %s", got)
	}
	if !KeyByID("BB").DiatonicPitchClasses()[10] || KeyByID("BB").DiatonicPitchClasses()[11] {
		t.Error("B♭ major pitch classes")
	}
}

func TestIntervals(t *testing.T) {
	n, ok := SpellInterval(Parse("C4"), Interval(3), Up)
	if !ok || n.Label(Letter, true) != "E♭4" {
		t.Errorf("C4 + m3 = %v", n.Label(Letter, true))
	}
	n, _ = SpellInterval(Parse("C4"), Interval(7), Down)
	if n.Label(Letter, true) != "F3" {
		t.Errorf("C4 - P5 = %v", n.Label(Letter, true))
	}
	if IntervalBetween(60, 67).Zh() != "纯五度" {
		t.Error("between")
	}
}

func TestChords(t *testing.T) {
	cases := map[string][]int{
		"C 大三和弦":        {60, 64, 67},
		"Am 小三和弦（第一转位）": {60, 64, 69},
		"G7 属七和弦":       {55, 59, 62, 65},
		"":              {60, 64},
	}
	for want, keys := range cases {
		if got := NameChord(keys, Letter, false); got != want {
			t.Errorf("%v = %q, want %q", keys, got, want)
		}
	}
}
