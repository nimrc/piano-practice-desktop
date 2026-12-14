package music

import (
	"fmt"
	"slices"
)

type Key struct {
	ID     string
	Zh     string
	Fifths int
}

var Keys = []Key{
	{"C", "C 大调", 0}, {"G", "G 大调", 1}, {"D", "D 大调", 2}, {"A", "A 大调", 3},
	{"F", "F 大调", -1}, {"BB", "B♭ 大调", -2}, {"EB", "E♭ 大调", -3},
}

func KeyByID(id string) Key {
	for _, k := range Keys {
		if k.ID == id {
			return k
		}
	}
	return Keys[0]
}

func (k Key) PreferFlat() bool { return k.Fifths < 0 }

func (k Key) DiatonicPitchClasses() map[int]bool {
	tonic := FloorMod(k.Fifths*7, 12)
	out := map[int]bool{}
	for _, s := range whitePitchClasses {
		out[(tonic+s)%12] = true
	}
	return out
}

func (k Key) Spell(midi int) Spelled { return FromMidi(midi, k.PreferFlat()) }

var (
	sharpLetters     = []int{3, 0, 4, 1, 5, 2, 6} // F C G D A E B
	flatLetters      = []int{6, 2, 5, 1, 4, 0, 3} // B E A D G C F
	trebleSharpSteps = []int{10, 7, 11, 8, 5, 9, 6}
	trebleFlatSteps  = []int{6, 9, 5, 8, 4, 7, 3}
	bassSharpSteps   = []int{-4, -7, -3, -6, -9, -5, -8}
	bassFlatSteps    = []int{-8, -5, -9, -6, -10, -7, -11}
)

// AccidentalForLetter is the accidental the signature implies for letter.
func AccidentalForLetter(fifths, letter int) int {
	if fifths > 0 && slices.Contains(sharpLetters[:fifths], letter) {
		return 1
	}
	if fifths < 0 && slices.Contains(flatLetters[:-fifths], letter) {
		return -1
	}
	return 0
}

// SignatureSteps are the steps where a signature's sharps or flats sit on clef.
func SignatureSteps(fifths int, clef Clef) []int {
	switch {
	case fifths > 0:
		if clef == Treble {
			return trebleSharpSteps[:min(fifths, 7)]
		}
		return bassSharpSteps[:min(fifths, 7)]
	case fifths < 0:
		if clef == Treble {
			return trebleFlatSteps[:min(-fifths, 7)]
		}
		return bassFlatSteps[:min(-fifths, 7)]
	}
	return nil
}

func AutoClef(midi int) Clef {
	if midi >= 60 {
		return Treble
	}
	return Bass
}

func AutoClefOf(n Spelled) Clef {
	if n.Step() >= 0 {
		return Treble
	}
	return Bass
}

// StaffRange is the steps of the bottom and top lines.
func StaffRange(c Clef) (bottom, top int) {
	if c == Treble {
		return 2, 10
	}
	return -10, -2
}

// MiddleStep is the middle line's step.
func MiddleStep(c Clef) int {
	if c == Treble {
		return 6
	}
	return -6
}

// LedgerSteps are the steps needing a ledger line for a note on step.
func LedgerSteps(step int, c Clef) []int {
	bottom, top := StaffRange(c)
	var out []int
	if step <= bottom-2 {
		for s := bottom - 2; s >= step; s-- {
			if (s-bottom)%2 == 0 {
				out = append(out, s)
			}
		}
	} else if step >= top+2 {
		for s := top + 2; s <= step; s++ {
			if (s-top)%2 == 0 {
				out = append(out, s)
			}
		}
	}
	return out
}

// Describe says where a note sits, as a beginner reads it.
func Describe(step int, c Clef) string {
	name := "高音谱表"
	if c == Bass {
		name = "低音谱表"
	}
	bottom, top := StaffRange(c)
	lineOrSpace := func(even bool) string {
		if even {
			return "线"
		}
		return "间"
	}
	var pos string
	switch {
	case step >= bottom && step <= top:
		off := step - bottom
		pos = fmt.Sprintf("第 %d %s", off/2+1, lineOrSpace(off%2 == 0))
	case step < bottom:
		below := bottom - step
		pos = fmt.Sprintf("下加 %d %s", (below+1)/2, lineOrSpace(below%2 == 0))
	default:
		above := step - top
		pos = fmt.Sprintf("上加 %d %s", (above+1)/2, lineOrSpace(above%2 == 0))
	}
	return name + " · " + pos + landmarkTag(step, c)
}

func landmarkTag(step int, c Clef) string {
	if step == 0 {
		return "（中央 C）"
	}
	switch {
	case c == Treble && step == 4:
		return "（高音 G 锚点）"
	case c == Treble && step == 7:
		return "（高音 C 锚点）"
	case c == Bass && step == -4:
		return "（低音 F 锚点）"
	case c == Bass && step == -7:
		return "（低音 C 锚点）"
	}
	return ""
}

// Landmark is an anchor note drawn as a faint guide line.
type Landmark struct {
	Note Spelled
	Clef Clef
}

var Landmarks = []Landmark{
	{Parse("C5"), Treble}, {Parse("G4"), Treble}, {Parse("C4"), Treble}, {Parse("F3"), Bass}, {Parse("C3"), Bass},
}
