// Package input turns MIDI bytes and on-screen keys into one stream of note
// events and tracks what sounds.
package input

import "slices"

type MsgKind int

const (
	MsgNoteOn MsgKind = iota
	MsgNoteOff
	MsgControl
)

// Message is a decoded MIDI channel message.
type Message struct {
	Kind    MsgKind
	Channel int
	Note    int // or controller
	Value   int // velocity or controller value
}

const CCSustain = 64

// Parser turns a MIDI byte stream into messages: running status, real-time
// bytes anywhere, SysEx skipped; note-on with velocity 0 is a note-off.
type Parser struct {
	status int
	data   [2]int
	count  int
	sysex  bool
}

func (p *Parser) Feed(bytes []byte, out func(Message)) {
	for _, by := range bytes {
		b := int(by)
		switch {
		case b >= 0xF8:
			continue
		case b == 0xF0:
			p.sysex, p.status = true, 0
			continue
		case b == 0xF7:
			p.sysex = false
			continue
		case b >= 0x80:
			p.sysex = false
			// System common messages cancel running status.
			p.status = 0
			if b < 0xF0 {
				p.status = b
			}
			p.count = 0
			continue
		}
		if p.sysex || p.status == 0 {
			continue
		}
		p.data[p.count] = b
		p.count++
		n := 2
		if k := p.status & 0xF0; k == 0xC0 || k == 0xD0 {
			n = 1
		}
		if p.count == n {
			p.count = 0
			if m, ok := decode(p.status, p.data); ok {
				out(m)
			}
		}
	}
}

func (p *Parser) Parse(bytes []byte) []Message {
	var out []Message
	p.Feed(bytes, func(m Message) { out = append(out, m) })
	return out
}

func decode(status int, d [2]int) (Message, bool) {
	ch := status & 0x0F
	switch status & 0xF0 {
	case 0x90:
		if d[1] == 0 {
			return Message{MsgNoteOff, ch, d[0], 0}, true
		}
		return Message{MsgNoteOn, ch, d[0], d[1]}, true
	case 0x80:
		return Message{MsgNoteOff, ch, d[0], 0}, true
	case 0xB0:
		return Message{MsgControl, ch, d[0], d[1]}, true
	}
	return Message{}, false
}

// Held tracks which keys sound given key presses and the sustain pedal.
type Held struct {
	down, sustained map[int]bool
	Pedal           bool
}

func (h *Held) init() {
	if h.down == nil {
		h.down, h.sustained = map[int]bool{}, map[int]bool{}
	}
}

func (h *Held) NoteOn(n int) {
	h.init()
	h.down[n] = true
	delete(h.sustained, n)
}

func (h *Held) NoteOff(n int) {
	h.init()
	if h.down[n] {
		delete(h.down, n)
		if h.Pedal {
			h.sustained[n] = true
		}
	}
}

func (h *Held) Sustain(v int) {
	h.init()
	h.Pedal = v >= 64
	if !h.Pedal {
		clear(h.sustained)
	}
}

func (h *Held) Clear() {
	h.init()
	clear(h.down)
	clear(h.sustained)
	h.Pedal = false
}

// Sounding is the sorted keys down or held by the pedal.
func (h *Held) Sounding() []int {
	var out []int
	for k := range h.down {
		out = append(out, k)
	}
	for k := range h.sustained {
		if !h.down[k] {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func (h *Held) KeysDown() []int {
	var out []int
	for k := range h.down {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

type Source int

const (
	FromMIDI Source = iota
	FromScreen
)

type EventKind int

const (
	NoteOn EventKind = iota
	NoteOff
	Pedal
)

// Event is a key or pedal change at Time, host-clock nanoseconds.
type Event struct {
	Kind     EventKind
	Midi     int
	Velocity int
	Down     bool // pedal
	Time     int64
	Source   Source
}

// ChordWindowMs groups note-ons within this many ms of a group's first key
// into one chord: hand-played block chords spread up to ~40 ms, the quickest
// beginner legato is 125 ms between onsets.
const ChordWindowMs = 50

// Onsets is what was played, grouped by onset only: the last Keep notes or
// chords, oldest first.
type Onsets struct {
	Groups [][]int
	start  int64
	Keep   int
}

func (o Onsets) On(e Event) Onsets {
	if e.Kind != NoteOn {
		return o
	}
	keep := o.Keep
	if keep == 0 {
		keep = 4
	}
	next := Onsets{Groups: slices.Clone(o.Groups), start: o.start, Keep: keep}
	if n := len(next.Groups); n > 0 && e.Time-o.start <= ChordWindowMs*1_000_000 {
		g := next.Groups[n-1]
		if !slices.Contains(g, e.Midi) {
			g = append(slices.Clone(g), e.Midi)
			slices.Sort(g)
		}
		next.Groups[n-1] = g
		return next
	}
	next.Groups = append(next.Groups, []int{e.Midi})
	if len(next.Groups) > keep {
		next.Groups = next.Groups[len(next.Groups)-keep:]
	}
	next.start = e.Time
	return next
}

func (o Onsets) Latest() []int {
	if len(o.Groups) == 0 {
		return nil
	}
	return o.Groups[len(o.Groups)-1]
}

// AppChannel is the 0-based channel the app plays on (MIDI channel 2), so
// accompaniment note-offs never cut the student's channel-1 notes.
const AppChannel = 1

// LoopbackWindowNs is how close to a sent note an incoming one on the app's
// channel counts as the keyboard's Soft-Thru echo.
const LoopbackWindowNs = 100_000_000

// Loopback remembers when the app last sent each pitch on its channel.
type Loopback struct {
	last [128]int64
	set  [128]bool
}

func (l *Loopback) Record(midi int, t int64) {
	if midi < 0 || midi > 127 {
		return
	}
	l.last[midi], l.set[midi] = t, true
}

func (l *Loopback) IsEcho(channel, midi int, t, window int64) bool {
	if channel != AppChannel || midi < 0 || midi > 127 || !l.set[midi] {
		return false
	}
	d := t - l.last[midi]
	return d <= window && d >= -window
}

// Hub merges MIDI and on-screen keys and tracks what sounds. Not safe for
// concurrent use: feed it on the UI thread.
type Hub struct {
	held      Held
	listeners map[int]func(Event)
	next      int
	OnChange  func(sounding []int, pedal bool)
}

func (h *Hub) Emit(e Event) {
	switch e.Kind {
	case NoteOn:
		h.held.NoteOn(e.Midi)
	case NoteOff:
		h.held.NoteOff(e.Midi)
	case Pedal:
		v := 0
		if e.Down {
			v = 127
		}
		h.held.Sustain(v)
	}
	if h.OnChange != nil {
		h.OnChange(h.held.Sounding(), h.held.Pedal)
	}
	ids := make([]int, 0, len(h.listeners))
	for id := range h.listeners {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if f := h.listeners[id]; f != nil {
			f(e)
		}
	}
}

func (h *Hub) Reset() {
	h.held.Clear()
	if h.OnChange != nil {
		h.OnChange(nil, false)
	}
}

func (h *Hub) Sounding() []int { return h.held.Sounding() }
func (h *Hub) Pedal() bool     { return h.held.Pedal }

// Subscribe calls f for every event until the returned cancel is called.
func (h *Hub) Subscribe(f func(Event)) (cancel func()) {
	if h.listeners == nil {
		h.listeners = map[int]func(Event){}
	}
	h.next++
	id := h.next
	h.listeners[id] = f
	return func() { delete(h.listeners, id) }
}

// Decoder turns MIDI packets into events, dropping the app's own echoes.
type Decoder struct {
	parser   Parser
	Loopback *Loopback
}

func (d *Decoder) Feed(data []byte, t int64, out func(Event)) {
	d.parser.Feed(data, func(m Message) {
		switch m.Kind {
		case MsgNoteOn, MsgNoteOff:
			if d.Loopback != nil && d.Loopback.IsEcho(m.Channel, m.Note, t, LoopbackWindowNs) {
				return
			}
			if m.Kind == MsgNoteOn {
				out(Event{Kind: NoteOn, Midi: m.Note, Velocity: m.Value, Time: t, Source: FromMIDI})
			} else {
				out(Event{Kind: NoteOff, Midi: m.Note, Time: t, Source: FromMIDI})
			}
		case MsgControl:
			if m.Note == CCSustain {
				out(Event{Kind: Pedal, Down: m.Value >= 64, Time: t})
			}
		}
	})
}
