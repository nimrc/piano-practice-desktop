package score

import (
	"archive/zip"
	"bytes"
	"slices"
	"testing"
)

// Two parts; the student part on a grand staff. Bars: |: 1 | 2 |1. 3 :|2. 4 |
const sample = `<?xml version="1.0" encoding="UTF-8"?>
<score-partwise version="3.1">
<work><work-title>Sample</work-title></work>
<part-list><score-part id="P1"><part-name>Student</part-name></score-part><score-part id="P2"><part-name>Teacher</part-name></score-part></part-list>
<part id="P1">
<measure number="1">
<attributes><divisions>2</divisions><key><fifths>0</fifths></key><time><beats>2</beats><beat-type>4</beat-type></time><staves>2</staves>
<clef number="1"><sign>G</sign><line>2</line></clef><clef number="2"><sign>F</sign><line>4</line></clef></attributes>
<direction><sound tempo="72"/></direction>
<barline location="left"><repeat direction="forward"/></barline>
` + `<note><grace/><pitch><step>B</step><octave>4</octave></pitch><type>eighth</type><staff>1</staff></note>` +
	`<note><pitch><step>C</step><octave>5</octave></pitch><duration>2</duration><staff>1</staff><notations><technical><fingering>5</fingering></technical><slur type="start" number="1"/></notations></note>` +
	`<note><pitch><step>D</step><octave>5</octave></pitch><duration>2</duration><staff>1</staff><notations><slur type="stop" number="1"/></notations></note>` +
	`<backup><duration>4</duration></backup>` +
	`<note><pitch><step>C</step><octave>3</octave></pitch><duration>4</duration><staff>2</staff></note>` +
	`<note><chord/><pitch><step>G</step><octave>3</octave></pitch><duration>4</duration><staff>2</staff></note>` + `
</measure>
<measure number="2">
` + `<note><pitch><step>E</step><octave>5</octave></pitch><duration>2</duration><staff>1</staff><tie type="start"/></note>` +
	`<note><pitch><step>E</step><octave>5</octave></pitch><duration>2</duration><staff>1</staff><tie type="stop"/></note>` +
	`<backup><duration>4</duration></backup><note><rest/><duration>4</duration><staff>2</staff></note>` + `
</measure>
<measure number="3">
<barline location="left"><ending number="1" type="start"/></barline>
` + `<note><pitch><step>F</step><alter>1</alter><octave>5</octave></pitch><duration>4</duration><staff>1</staff></note>` + `
<barline location="right"><ending number="1" type="stop"/><repeat direction="backward"/></barline>
</measure>
<measure number="4">
<barline location="left"><ending number="2" type="start"/></barline>
` + `<note><pitch><step>G</step><octave>5</octave></pitch><duration>4</duration><staff>1</staff></note>` + `
<barline location="right"><ending number="2" type="discontinue"/></barline>
</measure>
</part>
<part id="P2">
<measure number="1"><attributes><divisions>1</divisions></attributes>` + `<note><pitch><step>C</step><octave>4</octave></pitch><duration>2</duration></note>` + `</measure>
<measure number="2"><note><rest/><duration>2</duration></note></measure>
<measure number="3"><note><rest/><duration>2</duration></note></measure>
<measure number="4"><note><rest/><duration>2</duration></note></measure>
</part>
</score-partwise>`

func TestParseAndSteps(t *testing.T) {
	l, err := Load(sample)
	if err != nil {
		t.Fatal(err)
	}
	if l.Title != "Sample" || l.Measures != 4 || l.QuarterBpm != 72 || len(l.Sheet.Parts) != 2 {
		t.Fatalf("loaded %+v", l)
	}
	if got := PlayOrder(l.Sheet.Parts[0].Measures); !slices.Equal(got, []int{0, 1, 2, 0, 1, 3}) {
		t.Fatalf("play order %v", got)
	}
	s := l.Score
	first := s.Steps[0]
	if first.Measure != 0 || first.Time != 0 {
		t.Fatalf("first step %+v", first)
	}
	right := s.Expected(first, BothHands)
	if !right[72] || !right[48] || !right[55] || len(right) != 3 {
		t.Errorf("first chord %v", right)
	}
	if g := s.Graces(first, BothHands); !g[71] {
		t.Errorf("grace %v", g)
	}
	hands := map[Hand][]int{}
	for _, n := range first.Notes {
		if !n.Grace {
			hands[n.Hand] = append(hands[n.Hand], n.Midi)
		}
		if n.Midi == 72 && (n.Finger != 5 || !n.Slur) {
			t.Errorf("C5 %+v", n)
		}
	}
	if !slices.Equal(hands[Right], []int{72}) || len(hands[Left]) != 2 || !slices.Equal(hands[Teacher], []int{60}) {
		t.Errorf("hands %v", hands)
	}
	if !s.HasTeacher() {
		t.Error("teacher part")
	}
	// The tied E5 sounds a half note and its continuation is not played again.
	var tied *Step
	for i := range s.Steps {
		if s.Steps[i].Measure == 1 {
			tied = &s.Steps[i]
			break
		}
	}
	if tied == nil || tied.Notes[0].Duration != 0.5 || len(s.Expected(s.Steps[tied.Index+1], RightHand)) != 0 {
		t.Errorf("tie %+v", tied)
	}
	// Six bars of 2/4 played in total.
	if s.EndTime != 3 || s.Signature(0) != (TimeSignature{Beats: 2, BeatType: 4}) {
		t.Errorf("end %v sig %v", s.EndTime, s.Signature(0))
	}
	var fs bool
	for _, st := range s.Steps {
		if st.Measure == 2 && s.Expected(st, RightHand)[78] {
			fs = true
		}
	}
	if !fs {
		t.Error("F#5 in the first ending")
	}
}

func TestDecodeMXL(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("META-INF/container.xml")
	w.Write([]byte(`<container><rootfiles><rootfile full-path="score/a.xml"/></rootfiles></container>`))
	w, _ = z.Create("score/a.xml")
	w.Write([]byte("\ufeff" + sample))
	z.Close()
	text, err := Decode(buf.Bytes())
	if err != nil || len(text) != len(sample) {
		t.Fatalf("decode: %v", err)
	}
	if _, err := Decode([]byte("<html/>")); err == nil {
		t.Error("non-MusicXML accepted")
	}
}
