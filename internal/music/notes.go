// Package music holds note spelling, staff geometry, intervals and chord names.
package music

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type Clef int

const (
	Treble Clef = iota
	Bass
)

type Naming int

const (
	Letter Naming = iota
	Solfege
)

var (
	letters           = []string{"C", "D", "E", "F", "G", "A", "B"}
	solfegeNames      = []string{"do", "re", "mi", "fa", "sol", "la", "si"}
	letterSemitones   = []int{0, 2, 4, 5, 7, 9, 11}
	sharpSpelling     = [][2]int{{0, 0}, {0, 1}, {1, 0}, {1, 1}, {2, 0}, {3, 0}, {3, 1}, {4, 0}, {4, 1}, {5, 0}, {5, 1}, {6, 0}}
	flatSpelling      = [][2]int{{0, 0}, {1, -1}, {1, 0}, {2, -1}, {2, 0}, {3, 0}, {4, -1}, {4, 0}, {5, -1}, {5, 0}, {6, -1}, {6, 0}}
	whitePitchClasses = []int{0, 2, 4, 5, 7, 9, 11}
)

func FloorMod(a, n int) int { return ((a % n) + n) % n }

func FloorDiv(a, n int) int {
	q := a / n
	if (a%n != 0) && ((a < 0) != (n < 0)) {
		q--
	}
	return q
}

// Spelled is a note with a letter, so it has a line or space on the staff.
type Spelled struct {
	Letter     int // C = 0 … B = 6
	Accidental int // -2 … 2
	Octave     int
}

func (n Spelled) Midi() int { return (n.Octave+1)*12 + letterSemitones[n.Letter] + n.Accidental }

// Step is diatonic steps from middle C: C4 = 0, D4 = 1, B3 = -1.
func (n Spelled) Step() int { return (n.Octave-4)*7 + n.Letter }

func (n Spelled) AccidentalSymbol() string {
	switch n.Accidental {
	case -2:
		return "𝄫"
	case -1:
		return "♭"
	case 1:
		return "♯"
	case 2:
		return "𝄪"
	}
	return ""
}

func (n Spelled) Label(naming Naming, withOctave bool) string {
	o := ""
	if withOctave {
		o = strconv.Itoa(n.Octave)
	}
	if naming == Solfege {
		return n.AccidentalSymbol() + solfegeNames[n.Letter] + o
	}
	return letters[n.Letter] + n.AccidentalSymbol() + o
}

func (n Spelled) WithAccidental(a int) Spelled { n.Accidental = a; return n }

func FromMidi(midi int, preferFlat bool) Spelled {
	t := sharpSpelling
	if preferFlat {
		t = flatSpelling
	}
	s := t[FloorMod(midi, 12)]
	return Spelled{Letter: s[0], Accidental: s[1], Octave: FloorDiv(midi, 12) - 1}
}

// FromStep is the note on step (C4 = 0), raised or lowered by accidental.
func FromStep(step, accidental int) Spelled {
	return Spelled{Letter: FloorMod(step, 7), Accidental: accidental, Octave: 4 + FloorDiv(step, 7)}
}

// Parse reads "C4", "F#3", "Bb2".
func Parse(text string) Spelled {
	r := []rune(text)
	letter := slices.Index(letters, strings.ToUpper(string(r[0])))
	if letter < 0 {
		panic("bad note " + text)
	}
	i, acc := 1, 0
	for i < len(r) && strings.ContainsRune("#b♯♭", r[i]) {
		if r[i] == '#' || r[i] == '♯' {
			acc++
		} else {
			acc--
		}
		i++
	}
	o, err := strconv.Atoi(string(r[i:]))
	if err != nil {
		panic(fmt.Sprintf("bad note %s", text))
	}
	return Spelled{Letter: letter, Accidental: acc, Octave: o}
}

func IsWhiteKey(midi int) bool { return slices.Contains(whitePitchClasses, FloorMod(midi, 12)) }

func MidiLabel(midi int, naming Naming, preferFlat bool) string {
	return FromMidi(midi, preferFlat).Label(naming, true)
}

// Rand is a small seeded generator (SplitMix64), for reproducible drills.
type Rand struct{ state uint64 }

func NewRand(seed uint64) *Rand { return &Rand{state: seed} }

func (r *Rand) Uint64() uint64 {
	r.state += 0x9E3779B97F4A7C15
	z := r.state
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

// Intn returns a number in [0, n).
func (r *Rand) Intn(n int) int { return int(r.Uint64() % uint64(n)) }
