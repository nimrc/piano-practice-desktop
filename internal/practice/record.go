package practice

import (
	"math"
	"slices"
)

type RecKind int

const (
	RecOn RecKind = iota
	RecOff
	RecCursor
)

// RecEvent is one recorded event, TimeMs since the pass began. A cursor
// event moves the score cursor on replay (Step).
type RecEvent struct {
	TimeMs   int64
	Kind     RecKind
	Midi     int
	Velocity int
	Channel  Channel
	Step     int
}

func stableSorted(ev []RecEvent) []RecEvent {
	s := slices.Clone(ev)
	slices.SortStableFunc(s, func(a, b RecEvent) int { return int(a.TimeMs - b.TimeMs) })
	return s
}

type noteKey struct {
	midi int
	ch   Channel
}

// Recorder records a pass with host-clock nanoseconds; events before the
// start (a count-in) are clamped to 0.
type Recorder struct {
	start  int64
	events []RecEvent
	down   map[noteKey]bool
	order  []noteKey
}

func NewRecorder(startNanos int64) *Recorder {
	return &Recorder{start: startNanos, down: map[noteKey]bool{}}
}

func (r *Recorder) ms(nanos int64) int64 { return max(0, (nanos-r.start)/1_000_000) }

func (r *Recorder) On(nanos int64, midi, velocity int, ch Channel) {
	r.events = append(r.events, RecEvent{TimeMs: r.ms(nanos), Kind: RecOn, Midi: midi, Velocity: velocity, Channel: ch})
	k := noteKey{midi, ch}
	if !r.down[k] {
		r.down[k] = true
		r.order = append(r.order, k)
	}
}

func (r *Recorder) Off(nanos int64, midi int, ch Channel) {
	k := noteKey{midi, ch}
	if !r.down[k] {
		return
	}
	delete(r.down, k)
	r.order = slices.DeleteFunc(r.order, func(x noteKey) bool { return x == k })
	r.events = append(r.events, RecEvent{TimeMs: r.ms(nanos), Kind: RecOff, Midi: midi, Channel: ch})
}

func (r *Recorder) Cursor(nanos int64, step int) {
	r.events = append(r.events, RecEvent{TimeMs: r.ms(nanos), Kind: RecCursor, Step: step})
}

// Finish closes notes still held and returns the events in time order.
func (r *Recorder) Finish(nanos int64) []RecEvent {
	for _, k := range slices.Clone(r.order) {
		r.Off(nanos, k.midi, k.ch)
	}
	return stableSorted(r.events)
}

// Replay hands out recorded events as their time comes.
type Replay struct {
	sorted     []RecEvent
	next       int
	DurationMs int64
}

func NewReplay(ev []RecEvent) *Replay {
	s := stableSorted(ev)
	r := &Replay{sorted: s}
	if len(s) > 0 {
		r.DurationMs = s[len(s)-1].TimeMs
	}
	return r
}

func (r *Replay) Done() bool { return r.next >= len(r.sorted) }

func (r *Replay) Due(elapsedMs int64) []RecEvent {
	from := r.next
	for r.next < len(r.sorted) && r.sorted[r.next].TimeMs <= elapsedMs {
		r.next++
	}
	return r.sorted[from:r.next]
}

const (
	smfPPQ          = 480
	smfUsPerQuarter = 500_000
)

// WriteSMF writes a Standard MIDI File (format 0, 480 ticks a quarter at 120
// bpm). Student, other hand and teacher go to MIDI channels 1, 2 and 3.
func WriteSMF(events []RecEvent) []byte {
	us := smfUsPerQuarter
	track := []byte{0, 0xFF, 0x51, 3, byte(us >> 16), byte(us >> 8), byte(us)}
	var last int64
	for _, e := range stableSorted(events) {
		var status, vel int
		switch e.Kind {
		case RecOn:
			status, vel = 0x90|int(e.Channel), e.Velocity
		case RecOff:
			status = 0x80 | int(e.Channel)
		default:
			continue
		}
		tick := SMFTicks(e.TimeMs)
		track = append(track, VarLen(tick-last)...)
		last = tick
		track = append(track, byte(status), byte(e.Midi&0x7F), byte(min(127, max(0, vel))))
	}
	track = append(track, 0, 0xFF, 0x2F, 0)
	out := []byte("MThd")
	out = append(out, int32be(6)...)
	out = append(out, 0, 0, 0, 1, byte(smfPPQ>>8), byte(smfPPQ&0xFF))
	out = append(out, []byte("MTrk")...)
	out = append(out, int32be(len(track))...)
	return append(out, track...)
}

func SMFTicks(ms int64) int64 {
	return int64(math.Round(float64(ms) * 1000 * smfPPQ / smfUsPerQuarter))
}

func int32be(v int) []byte { return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }

func VarLen(v int64) []byte {
	b := []byte{byte(v & 0x7F)}
	v >>= 7
	for v > 0 {
		b = append([]byte{byte(v&0x7F | 0x80)}, b...)
		v >>= 7
	}
	return b
}
