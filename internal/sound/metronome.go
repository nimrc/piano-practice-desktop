package sound

import (
	"math"

	"github.com/egoist/mygo/audio"
	"github.com/nimrc/piano-practice-desktop/internal/hostclock"
)

const metroRate = 44100

// clicks is a stream of metronome clicks placed on exact frames: beat k
// (from first) starts at frame lead + (k-first)*framesPerBeat.
type clicks struct {
	pos           int64
	lead          int64
	framesPerBeat float64
	first         int64
	beatsPerBar   int
	accent        bool
	downbeat      func(int64) bool
}

func (c *clicks) SampleRate() int { return metroRate }
func (c *clicks) Channels() int   { return 1 }
func (c *clicks) Len() int64      { return -1 }

func (c *clicks) SetPosition(f int64) error {
	c.pos = f
	return nil
}

func (c *clicks) isDown(beat int64) bool {
	if c.downbeat != nil {
		return c.downbeat(beat)
	}
	b := int64(max(1, c.beatsPerBar))
	return (beat%b+b)%b == 0
}

func (c *clicks) Read(buf []float32) (int, error) {
	for i := range buf {
		f := c.pos - c.lead
		c.pos++
		buf[i] = 0
		if f < 0 {
			continue
		}
		k := int64(math.Floor(float64(f) / c.framesPerBeat))
		t := (float64(f) - float64(k)*c.framesPerBeat) / metroRate
		if t > 0.04 {
			continue
		}
		freq, gain := 1175.0, 0.35
		if c.accent && c.isDown(c.first+k) {
			freq, gain = 1760, 0.55
		}
		buf[i] = float32(gain * math.Exp(-t/0.008) * math.Sin(2*math.Pi*freq*t))
	}
	return len(buf), nil
}

type metronome struct {
	player      *audio.Player
	bpm         float64
	beatsPerBar int
	accent      bool
	downbeat    func(int64) bool
	// Beat first is heard at host time start.
	first int64
	start int64
}

// Timing describes the running metronome.
type Timing struct {
	Bpm         float64
	BeatsPerBar int
}

// StartMetronome clicks bpm beats a minute, beat 0 heard about 60 ms from
// now. downbeat overrides which beats are accented, for scores whose bars
// change length.
func (e *Engine) StartMetronome(bpm float64, beatsPerBar int, accent bool, downbeat func(int64) bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopMetronome()
	e.metro = e.newMetronome(bpm, beatsPerBar, accent, downbeat, 0, hostclock.Now()+int64(Lead)+60e6)
}

func (e *Engine) newMetronome(bpm float64, beatsPerBar int, accent bool, downbeat func(int64) bool, first, start int64) *metronome {
	now := hostclock.Now()
	lead := int64(float64(start-now-int64(Lead)) * metroRate / 1e9)
	c := &clicks{lead: max(0, lead), framesPerBeat: metroRate * 60 / bpm, first: first, beatsPerBar: beatsPerBar, accent: accent, downbeat: downbeat}
	m := &metronome{bpm: bpm, beatsPerBar: beatsPerBar, accent: accent, downbeat: downbeat, first: first, start: start}
	if !e.Muted {
		m.player = audio.NewPlayer(c)
		m.player.Play()
	}
	return m
}

// UpdateMetronome changes the tempo from the next beat, without a jump.
func (e *Engine) UpdateMetronome(bpm float64, beatsPerBar int, accent bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := e.metro
	if m == nil {
		return
	}
	now := hostclock.Now()
	next := int64(math.Floor(m.beatAt(now+int64(Lead)))) + 1
	at := m.hostAt(float64(next))
	e.stopMetronome()
	e.metro = e.newMetronome(bpm, beatsPerBar, accent, m.downbeat, next, at)
}

func (e *Engine) StopMetronome() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopMetronome()
}

func (e *Engine) stopMetronome() {
	if e.metro != nil && e.metro.player != nil {
		e.metro.player.Close()
	}
	e.metro = nil
}

// Metronome reports the running metronome's timing.
func (e *Engine) Metronome() (Timing, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.metro == nil {
		return Timing{}, false
	}
	return Timing{e.metro.bpm, e.metro.beatsPerBar}, true
}

func (m *metronome) beatAt(t int64) float64 {
	return float64(m.first) + float64(t-m.start)/1e9*m.bpm/60
}

func (m *metronome) hostAt(beat float64) int64 {
	return m.start + int64((beat-float64(m.first))*60/m.bpm*1e9)
}

// BeatAt is the beat (fractional, from 0) heard at host time t.
func (e *Engine) BeatAt(t int64) (float64, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.metro == nil {
		return 0, false
	}
	return e.metro.beatAt(t), true
}

// HostAtBeat is when beat is heard.
func (e *Engine) HostAtBeat(beat float64) (int64, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.metro == nil {
		return 0, false
	}
	return e.metro.hostAt(beat), true
}
