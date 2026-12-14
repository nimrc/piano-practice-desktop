package input

import (
	"reflect"
	"slices"
	"testing"
)

func parse(b ...byte) []Message {
	var p Parser
	return p.Parse(b)
}

func TestParser(t *testing.T) {
	cases := []struct {
		in   []byte
		want []Message
	}{
		{[]byte{0x90, 60, 100, 0x80, 60, 64}, []Message{{MsgNoteOn, 0, 60, 100}, {MsgNoteOff, 0, 60, 0}}},
		{[]byte{0x92, 64, 0}, []Message{{MsgNoteOff, 2, 64, 0}}},
		{[]byte{0x90, 60, 90, 64, 90, 60, 0}, []Message{{MsgNoteOn, 0, 60, 90}, {MsgNoteOn, 0, 64, 90}, {MsgNoteOff, 0, 60, 0}}},
		{[]byte{0x90, 0xF8, 60, 0xFE, 90}, []Message{{MsgNoteOn, 0, 60, 90}}},
		{[]byte{0xF0, 0x41, 0x10, 0x42, 0xF7, 0x90, 62, 70}, []Message{{MsgNoteOn, 0, 62, 70}}},
		{[]byte{0xB0, 64, 127, 0xC0, 5, 0x90, 60, 1}, []Message{{MsgControl, 0, 64, 127}, {MsgNoteOn, 0, 60, 1}}},
	}
	for _, c := range cases {
		if got := parse(c.in...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("% x: %v, want %v", c.in, got, c.want)
		}
	}
	var p Parser
	var out []Message
	p.Feed([]byte{0x90, 60}, func(m Message) { out = append(out, m) })
	p.Feed([]byte{100}, func(m Message) { out = append(out, m) })
	if len(out) != 1 || out[0].Value != 100 {
		t.Errorf("split %v", out)
	}
}

func TestHeld(t *testing.T) {
	var h Held
	h.NoteOn(60)
	h.Sustain(127)
	h.NoteOff(60)
	h.NoteOn(64)
	if !slices.Equal(h.Sounding(), []int{60, 64}) || !slices.Equal(h.KeysDown(), []int{64}) {
		t.Errorf("%v %v", h.Sounding(), h.KeysDown())
	}
	h.Sustain(0)
	h.NoteOff(64)
	if len(h.Sounding()) != 0 {
		t.Error(h.Sounding())
	}
}

func TestLoopback(t *testing.T) {
	var l Loopback
	t0 := int64(1_000_000_000)
	if l.IsEcho(AppChannel, 60, 0, LoopbackWindowNs) {
		t.Error("nothing sent")
	}
	l.Record(60, t0)
	for _, c := range []struct {
		ch, midi int
		at       int64
		want     bool
	}{
		{AppChannel, 60, t0, true}, {AppChannel, 60, t0 + LoopbackWindowNs, true}, {AppChannel, 60, t0 - LoopbackWindowNs - 1, false},
		{0, 60, t0, false}, {AppChannel, 61, t0, false},
	} {
		if l.IsEcho(c.ch, c.midi, c.at, LoopbackWindowNs) != c.want {
			t.Errorf("%+v", c)
		}
	}
	d := Decoder{Loopback: &l}
	var got []Event
	d.Feed([]byte{0x91, 60, 80, 0x90, 60, 80, 0xB0, 64, 127}, t0+10_000_000, func(e Event) { got = append(got, e) })
	if len(got) != 2 || got[0].Kind != NoteOn || got[1].Kind != Pedal || !got[1].Down {
		t.Errorf("decoded %+v", got)
	}
}

func on(m int, ms int64) Event {
	return Event{Kind: NoteOn, Midi: m, Velocity: 80, Time: ms * 1_000_000}
}
func off(m int, ms int64) Event { return Event{Kind: NoteOff, Midi: m, Time: ms * 1_000_000} }

func play(es ...Event) [][]int {
	var o Onsets
	for _, e := range es {
		o = o.On(e)
	}
	return o.Groups
}

func TestOnsets(t *testing.T) {
	d2, e2, f2, g2 := 38, 40, 41, 43
	single := [][]int{{d2}, {e2}, {f2}, {g2}}
	cases := []struct {
		name string
		got  [][]int
		want [][]int
	}{
		{"fast legato", play(on(d2, 0), on(e2, 125), off(d2, 225), on(f2, 250), off(e2, 350), on(g2, 375)), single},
		{"block chord", play(on(60, 0), on(64, 8), on(67, 15), off(60, 600)), [][]int{{60, 64, 67}}},
		{"pedal", play(Event{Kind: Pedal, Down: true}, on(d2, 10), off(d2, 300), on(e2, 400), on(f2, 800), on(g2, 1200)), single},
		{"chord over held", play(on(d2, 0), on(60, 500), on(64, 510), on(67, 520)), [][]int{{d2}, {60, 64, 67}}},
		{"window from first key", play(on(60, 0), on(62, 30), on(64, 60), on(65, 90)), [][]int{{60, 62}, {64, 65}}},
		{"keep four", play(on(60, 0), on(61, 300), on(62, 600), on(63, 900), on(64, 1200), on(65, 1500)), [][]int{{62}, {63}, {64}, {65}}},
	}
	for _, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: %v", c.name, c.got)
		}
	}
}

func TestHub(t *testing.T) {
	var h Hub
	var got []Event
	cancel := h.Subscribe(func(e Event) { got = append(got, e) })
	h.Emit(on(60, 0))
	h.Emit(Event{Kind: Pedal, Down: true})
	h.Emit(off(60, 1))
	if !slices.Equal(h.Sounding(), []int{60}) || !h.Pedal() || len(got) != 3 {
		t.Errorf("%v %v %d", h.Sounding(), h.Pedal(), len(got))
	}
	cancel()
	h.Emit(on(62, 2))
	if len(got) != 3 {
		t.Error("cancelled listener called")
	}
}
