// Package score reads MusicXML into a sheet the app engraves and a score of
// cursor steps the practice logic follows.
package score

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Sheet is a MusicXML score as printed. Part 0 is the student's; later
// parts (Beyer's teacher secondo) are accompaniment.
type Sheet struct {
	Title      string
	Parts      []*Part
	QuarterBpm float64 // the score's own tempo marking, 0 when it has none
}

type Part struct {
	Name     string
	Staves   int
	Measures []*Measure
}

type Clef struct {
	Sign string // "G", "F", "C"
	Line int
}

// Measure is one measure of a part; times are whole notes from its start.
type Measure struct {
	Number   string
	Length   float64
	Implicit bool
	// Clefs set at the measure's start, by staff (1-based); mid-measure
	// changes are in ClefChanges.
	Clefs       map[int]Clef
	ClefChanges []ClefChange
	Fifths      *int
	Time        *TimeSignature
	Notes       []*Note
	Directions  []Direction
	Left, Right Barline
}

type ClefChange struct {
	Offset float64
	Staff  int
	Clef   Clef
}

type Barline struct {
	Style   string // "light-heavy", "light-light", "heavy-light", ""
	Repeat  string // "forward", "backward", ""
	Ending  string // ending number, "" for none
	EndType string // "start", "stop", "discontinue"
}

// Direction is printed text above or below a staff: words, dynamics, a
// wedge or a metronome mark.
type Direction struct {
	Offset    float64
	Staff     int
	Placement string
	Words     string
	Dynamics  string
	Wedge     string // "crescendo", "diminuendo", "stop"
	Octave    int    // octave-shift: +1 for 8va (notes shown an octave lower), -1 for 8vb, 0 stop
	OctaveSet bool
}

type Beam struct {
	Number int
	Value  string // begin, continue, end, forward hook, backward hook
}

type Slur struct {
	Number    int
	Type      string // start, stop, continue
	Placement string
}

type Tuplet struct {
	Actual, Normal int
	Start, Stop    bool
	Bracket        bool
	Placement      string
}

// Note is a note or rest as printed. Midi is the sounding pitch; Step and
// Octave place it on the staff.
type Note struct {
	Offset      float64
	Length      float64 // printed length in whole notes (with tuplets); 0 for grace notes
	Staff       int
	Voice       string
	Rest        bool
	MeasureRest bool
	Hidden      bool // print-object="no"
	Grace       bool
	Chord       bool
	Letter      int // C = 0 … B = 6
	Alter       int
	Octave      int
	Midi        int
	Type        string
	Dots        int
	Accidental  string
	Stem        string
	Beams       []Beam
	TieStart    bool
	TieStop     bool
	Slurs       []Slur
	Finger      string
	Staccato    bool
	Accent      bool
	Tenuto      bool
	Fermata     bool
	Tuplet      *Tuplet
	DisplayStep int // rest position, when the score gives one: steps from C4
	HasDisplay  bool
	// OctaveShift is how many octaves the note is printed below its pitch (8va).
	OctaveShift int
}

// StaffStep is where the note is printed: diatonic steps from middle C.
func (n *Note) StaffStep() int { return (n.Octave-4-n.OctaveShift)*7 + n.Letter }

// Decode reads .musicxml / .xml text or a compressed .mxl into MusicXML text.
func Decode(data []byte) (string, error) {
	if len(data) >= 2 && data[0] == 'P' && data[1] == 'K' {
		return unzip(data)
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	if !strings.Contains(text, "<score-partwise") && !strings.Contains(text, "<score-timewise") {
		return "", errors.New("不是 MusicXML 文件")
	}
	return text, nil
}

var fullPath = regexp.MustCompile(`full-path="([^"]+)"`)

func unzip(data []byte) (string, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("不是 MusicXML 文件")
	}
	read := func(f *zip.File) []byte {
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		defer rc.Close()
		b, _ := io.ReadAll(io.LimitReader(rc, 64<<20))
		return b
	}
	files := map[string]*zip.File{}
	for _, f := range r.File {
		files[f.Name] = f
	}
	if c := files["META-INF/container.xml"]; c != nil {
		if m := fullPath.FindSubmatch(read(c)); m != nil {
			if f := files[string(m[1])]; f != nil {
				return Decode(read(f))
			}
		}
	}
	for _, f := range r.File {
		if !strings.HasPrefix(f.Name, "META-INF/") && (strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".musicxml")) {
			return Decode(read(f))
		}
	}
	return "", errors.New("压缩包里没有 MusicXML")
}

// XML shapes of the elements read.

type xPitch struct {
	Step   string  `xml:"step"`
	Alter  float64 `xml:"alter"`
	Octave int     `xml:"octave"`
}

type xNote struct {
	Print string    `xml:"print-object,attr"`
	Grace *struct{} `xml:"grace"`
	Chord *struct{} `xml:"chord"`
	Pitch *xPitch   `xml:"pitch"`
	Rest  *struct {
		Measure       string `xml:"measure,attr"`
		DisplayStep   string `xml:"display-step"`
		DisplayOctave *int   `xml:"display-octave"`
	} `xml:"rest"`
	Unpitched *struct{} `xml:"unpitched"`
	Duration  float64   `xml:"duration"`
	Ties      []struct {
		Type string `xml:"type,attr"`
	} `xml:"tie"`
	Voice      string   `xml:"voice"`
	Type       string   `xml:"type"`
	Dots       []string `xml:"dot"`
	Accidental string   `xml:"accidental"`
	TimeMod    *struct {
		Actual int `xml:"actual-notes"`
		Normal int `xml:"normal-notes"`
	} `xml:"time-modification"`
	Stem  string `xml:"stem"`
	Staff int    `xml:"staff"`
	Beams []struct {
		Number int    `xml:"number,attr"`
		Value  string `xml:",chardata"`
	} `xml:"beam"`
	Notations []struct {
		Tied []struct {
			Type string `xml:"type,attr"`
		} `xml:"tied"`
		Slurs []struct {
			Type      string `xml:"type,attr"`
			Number    int    `xml:"number,attr"`
			Placement string `xml:"placement,attr"`
		} `xml:"slur"`
		Tuplets []struct {
			Type      string `xml:"type,attr"`
			Bracket   string `xml:"bracket,attr"`
			Placement string `xml:"placement,attr"`
		} `xml:"tuplet"`
		Technical struct {
			Fingering []string `xml:"fingering"`
		} `xml:"technical"`
		Articulations struct {
			Staccato *struct{} `xml:"staccato"`
			Accent   *struct{} `xml:"accent"`
			Tenuto   *struct{} `xml:"tenuto"`
		} `xml:"articulations"`
		Fermata []struct{} `xml:"fermata"`
	} `xml:"notations"`
}

type xAttributes struct {
	Divisions *float64 `xml:"divisions"`
	Key       *struct {
		Fifths int `xml:"fifths"`
	} `xml:"key"`
	Time *struct {
		Beats    string `xml:"beats"`
		BeatType int    `xml:"beat-type"`
	} `xml:"time"`
	Staves int `xml:"staves"`
	Clefs  []struct {
		Number int    `xml:"number,attr"`
		Sign   string `xml:"sign"`
		Line   int    `xml:"line"`
	} `xml:"clef"`
}

type xDirection struct {
	Placement string `xml:"placement,attr"`
	Types     []struct {
		Words    []string `xml:"words"`
		Dynamics *struct {
			Inner []struct {
				XMLName xml.Name
			} `xml:",any"`
		} `xml:"dynamics"`
		Wedge *struct {
			Type string `xml:"type,attr"`
		} `xml:"wedge"`
		OctaveShift *struct {
			Type string `xml:"type,attr"`
			Size int    `xml:"size,attr"`
		} `xml:"octave-shift"`
		Metronome *struct {
			BeatUnit  string  `xml:"beat-unit"`
			Dot       *string `xml:"beat-unit-dot"`
			PerMinute string  `xml:"per-minute"`
		} `xml:"metronome"`
	} `xml:"direction-type"`
	Staff int `xml:"staff"`
	Sound *struct {
		Tempo string `xml:"tempo,attr"`
	} `xml:"sound"`
}

type xBarline struct {
	Location string `xml:"location,attr"`
	Style    string `xml:"bar-style"`
	Repeat   *struct {
		Direction string `xml:"direction,attr"`
	} `xml:"repeat"`
	Ending *struct {
		Number string `xml:"number,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"ending"`
}

type xSound struct {
	Tempo string `xml:"tempo,attr"`
}

var stepLetters = map[string]int{"C": 0, "D": 1, "E": 2, "F": 3, "G": 4, "A": 5, "B": 6}
var letterSemis = []int{0, 2, 4, 5, 7, 9, 11}

// Parse reads MusicXML text (score-partwise) into a sheet.
func Parse(text string) (*Sheet, error) {
	d := xml.NewDecoder(strings.NewReader(text))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	sh := &Sheet{}
	names := map[string]string{}
	var order []string
	var workTitle, movementTitle string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("这份乐谱读不出来。")
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "score-timewise":
			return nil, errors.New("这份乐谱读不出来。")
		case "work-title":
			_ = d.DecodeElement(&workTitle, &se)
		case "movement-title":
			_ = d.DecodeElement(&movementTitle, &se)
		case "score-part":
			var sp struct {
				ID   string `xml:"id,attr"`
				Name string `xml:"part-name"`
			}
			_ = d.DecodeElement(&sp, &se)
			names[sp.ID] = sp.Name
			order = append(order, sp.ID)
		case "part":
			id := attr(se, "id")
			p, err := parsePart(d, sh)
			if err != nil {
				return nil, err
			}
			p.Name = names[id]
			sh.Parts = append(sh.Parts, p)
		}
	}
	_ = order
	if len(sh.Parts) == 0 || len(sh.Parts[0].Measures) == 0 {
		return nil, errors.New("这份乐谱读不出来。")
	}
	sh.Title = strings.TrimSpace(workTitle)
	if sh.Title == "" {
		sh.Title = strings.TrimSpace(movementTitle)
	}
	return sh, nil
}

func attr(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func parsePart(d *xml.Decoder, sh *Sheet) (*Part, error) {
	p := &Part{Staves: 1}
	divisions := 1.0
	octave := map[int]int{} // octave shift by staff
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, errors.New("这份乐谱读不出来。")
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == "part" {
				return p, nil
			}
		case xml.StartElement:
			if t.Name.Local != "measure" {
				_ = d.Skip()
				continue
			}
			m := &Measure{Number: attr(t, "number"), Implicit: attr(t, "implicit") == "yes", Clefs: map[int]Clef{}}
			if err := parseMeasure(d, m, p, sh, &divisions, octave); err != nil {
				return nil, err
			}
			p.Measures = append(p.Measures, m)
		}
	}
}

func parseMeasure(d *xml.Decoder, m *Measure, p *Part, sh *Sheet, divisions *float64, octave map[int]int) error {
	t, longest, lastOnset := 0.0, 0.0, 0.0
	dur := func(v float64) float64 { return v / *divisions / 4 }
	for {
		tok, err := d.Token()
		if err != nil {
			return errors.New("这份乐谱读不出来。")
		}
		if e, ok := tok.(xml.EndElement); ok && e.Name.Local == "measure" {
			m.Length = longest
			return nil
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "attributes":
			var a xAttributes
			if err := d.DecodeElement(&a, &se); err != nil {
				return errors.New("这份乐谱读不出来。")
			}
			if a.Divisions != nil && *a.Divisions > 0 {
				*divisions = *a.Divisions
			}
			if a.Staves > 0 {
				p.Staves = a.Staves
			}
			if a.Key != nil {
				f := a.Key.Fifths
				m.Fifths = &f
			}
			if a.Time != nil {
				beats := 0
				for _, part := range strings.Split(a.Time.Beats, "+") {
					n, _ := strconv.Atoi(strings.TrimSpace(part))
					beats += n
				}
				if beats > 0 && a.Time.BeatType > 0 {
					m.Time = &TimeSignature{Beats: beats, BeatType: a.Time.BeatType}
				}
			}
			for _, c := range a.Clefs {
				n := max(c.Number, 1)
				cl := Clef{Sign: c.Sign, Line: c.Line}
				if t > 1e-9 {
					m.ClefChanges = append(m.ClefChanges, ClefChange{Offset: t, Staff: n, Clef: cl})
				} else {
					m.Clefs[n] = cl
				}
			}
		case "backup", "forward":
			var v struct {
				Duration float64 `xml:"duration"`
			}
			_ = d.DecodeElement(&v, &se)
			if se.Name.Local == "backup" {
				t -= dur(v.Duration)
			} else {
				t += dur(v.Duration)
				longest = max(longest, t)
			}
		case "note":
			var x xNote
			if err := d.DecodeElement(&x, &se); err != nil {
				return errors.New("这份乐谱读不出来。")
			}
			n := &Note{Staff: max(x.Staff, 1), Voice: x.Voice, Type: x.Type, Dots: len(x.Dots), Accidental: x.Accidental, Stem: x.Stem}
			if n.Voice == "" {
				n.Voice = "1"
			}
			n.Grace = x.Grace != nil
			n.Chord = x.Chord != nil
			length := dur(x.Duration)
			if n.Grace {
				length = 0
			}
			n.Length = length
			if n.Chord {
				n.Offset = lastOnset
			} else {
				n.Offset = t
				lastOnset = t
				t += length
			}
			longest = max(longest, t)
			switch {
			case x.Pitch != nil:
				n.Letter = stepLetters[strings.ToUpper(x.Pitch.Step)]
				n.Alter = int(math.Round(x.Pitch.Alter))
				n.Octave = x.Pitch.Octave
				n.Midi = (n.Octave+1)*12 + letterSemis[n.Letter] + n.Alter
				n.OctaveShift = octave[n.Staff]
			case x.Rest != nil:
				n.Rest = true
				n.Hidden = x.Print == "no"
				n.MeasureRest = x.Rest.Measure == "yes" || (x.Type == "" && !n.Chord)
				if x.Rest.DisplayStep != "" && x.Rest.DisplayOctave != nil {
					n.HasDisplay = true
					n.DisplayStep = (*x.Rest.DisplayOctave-4)*7 + stepLetters[strings.ToUpper(x.Rest.DisplayStep)]
				}
			default:
				n.Rest = true
			}
			for _, tie := range x.Ties {
				switch tie.Type {
				case "start":
					n.TieStart = true
				case "stop":
					n.TieStop = true
				}
			}
			for _, b := range x.Beams {
				n.Beams = append(n.Beams, Beam{Number: max(b.Number, 1), Value: strings.TrimSpace(b.Value)})
			}
			for _, nt := range x.Notations {
				for _, tied := range nt.Tied {
					switch tied.Type {
					case "start":
						n.TieStart = true
					case "stop":
						n.TieStop = true
					}
				}
				for _, s := range nt.Slurs {
					n.Slurs = append(n.Slurs, Slur{Number: max(s.Number, 1), Type: s.Type, Placement: s.Placement})
				}
				for _, f := range nt.Technical.Fingering {
					if f = strings.TrimSpace(f); f != "" && n.Finger == "" {
						n.Finger = f
					}
				}
				n.Staccato = n.Staccato || nt.Articulations.Staccato != nil
				n.Accent = n.Accent || nt.Articulations.Accent != nil
				n.Tenuto = n.Tenuto || nt.Articulations.Tenuto != nil
				n.Fermata = n.Fermata || len(nt.Fermata) > 0
				for _, tp := range nt.Tuplets {
					if n.Tuplet == nil {
						n.Tuplet = &Tuplet{}
					}
					switch tp.Type {
					case "start":
						n.Tuplet.Start = true
						n.Tuplet.Bracket = tp.Bracket == "yes"
						n.Tuplet.Placement = tp.Placement
					case "stop":
						n.Tuplet.Stop = true
					}
				}
			}
			if x.TimeMod != nil && x.TimeMod.Actual > 0 {
				if n.Tuplet == nil {
					n.Tuplet = &Tuplet{}
				}
				n.Tuplet.Actual, n.Tuplet.Normal = x.TimeMod.Actual, x.TimeMod.Normal
			}
			m.Notes = append(m.Notes, n)
		case "direction":
			var x xDirection
			if err := d.DecodeElement(&x, &se); err != nil {
				return errors.New("这份乐谱读不出来。")
			}
			dir := Direction{Offset: t, Staff: max(x.Staff, 1), Placement: x.Placement}
			for _, dt := range x.Types {
				dir.Words += strings.Join(dt.Words, " ")
				if dt.Dynamics != nil {
					for _, in := range dt.Dynamics.Inner {
						dir.Dynamics += in.XMLName.Local
					}
				}
				if dt.Wedge != nil {
					dir.Wedge = dt.Wedge.Type
				}
				if dt.OctaveShift != nil {
					dir.OctaveSet = true
					size := dt.OctaveShift.Size
					if size == 0 {
						size = 8
					}
					shift := 1
					if size >= 15 {
						shift = 2
					}
					switch dt.OctaveShift.Type {
					case "down": // printed lower than sounding: 8va
						dir.Octave = shift
					case "up":
						dir.Octave = -shift
					default:
						dir.Octave = 0
					}
					octave[dir.Staff] = dir.Octave
				}
				if dt.Metronome != nil && sh.QuarterBpm == 0 {
					if bpm, err := strconv.ParseFloat(strings.TrimSpace(dt.Metronome.PerMinute), 64); err == nil && bpm > 0 {
						sh.QuarterBpm = bpm * beatUnitQuarters(dt.Metronome.BeatUnit, dt.Metronome.Dot != nil)
					}
				}
			}
			if x.Sound != nil && sh.QuarterBpm == 0 {
				if bpm, err := strconv.ParseFloat(x.Sound.Tempo, 64); err == nil && bpm > 0 {
					sh.QuarterBpm = bpm
				}
			}
			m.Directions = append(m.Directions, dir)
		case "sound":
			var s xSound
			_ = d.DecodeElement(&s, &se)
			if bpm, err := strconv.ParseFloat(s.Tempo, 64); err == nil && bpm > 0 && sh.QuarterBpm == 0 {
				sh.QuarterBpm = bpm
			}
		case "barline":
			var b xBarline
			_ = d.DecodeElement(&b, &se)
			bl := Barline{Style: b.Style}
			if b.Repeat != nil {
				bl.Repeat = b.Repeat.Direction
			}
			if b.Ending != nil {
				bl.Ending, bl.EndType = b.Ending.Number, b.Ending.Type
			}
			if b.Location == "left" {
				m.Left = mergeBar(m.Left, bl)
			} else {
				m.Right = mergeBar(m.Right, bl)
			}
		default:
			_ = d.Skip()
		}
	}
}

func mergeBar(a, b Barline) Barline {
	if b.Style != "" {
		a.Style = b.Style
	}
	if b.Repeat != "" {
		a.Repeat = b.Repeat
	}
	if b.Ending != "" {
		a.Ending, a.EndType = b.Ending, b.EndType
	}
	return a
}

func beatUnitQuarters(unit string, dot bool) float64 {
	q := map[string]float64{"whole": 4, "half": 2, "quarter": 1, "eighth": 0.5, "16th": 0.25}[unit]
	if q == 0 {
		q = 1
	}
	if dot {
		q *= 1.5
	}
	return q
}
