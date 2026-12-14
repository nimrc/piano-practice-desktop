package sound

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/nimrc/piano-practice-desktop/internal/hostclock"
)

// Tags tell who started a note, so Cancel silences the app's playback
// without touching the student's keys.
const (
	TagKeys = 0
	TagApp  = 1
)

// Lead is how far ahead of what is heard mygo's output mixes
// (audio.LatencyInteractive).
const Lead = 40 * time.Millisecond

const (
	undampedFrom = 89 // F6 and above have no dampers
	fastRelease  = 0.07
	level        = 0.55
)

type key struct{ tag, midi int }

type voice struct {
	players []*audio.Player
	midi    int
}

// Engine plays notes and the metronome. Safe for concurrent use.
type Engine struct {
	mu       sync.Mutex
	samples  *Samples
	sounding map[key]*voice
	pedal    map[int]bool
	held     map[key]bool // released while the pedal is down
	gen      map[int]int
	metro    *metronome
	Muted    bool
}

func NewEngine() *Engine {
	return &Engine{sounding: map[key]*voice{}, pedal: map[int]bool{}, held: map[key]bool{}, gen: map[int]int{}}
}

// SetSamples switches from the synth to the sampled piano.
func (e *Engine) SetSamples(s *Samples) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.samples = s
}

func (e *Engine) Sampled() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.samples != nil
}

// NoteOn starts midi at velocity 1..127 now.
func (e *Engine) NoteOn(midi, velocity, tag int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.noteOn(midi, velocity, tag)
}

func (e *Engine) noteOn(midi, velocity, tag int) {
	k := key{tag, midi}
	if v := e.sounding[k]; v != nil {
		release(v, fastRelease, 0)
	}
	delete(e.held, k)
	if e.Muted {
		delete(e.sounding, k)
		return
	}
	vel := min(1, max(0.01, float64(velocity)/127))
	v := &voice{midi: midi}
	if e.samples != nil {
		loud := (0.12 + 0.88*math.Pow(vel, 1.6)) * e.samples.Gain * level
		for _, p := range e.samples.Pick(midi, vel) {
			pl := audio.NewPlayer(newLowpass(p.Zone, p.Speed, vel)).SetSpeed(p.Speed).SetVolume(loud * p.Gain)
			pl.Play()
			v.players = append(v.players, pl)
		}
	} else {
		pl := synth(midi).NewPlayer().SetVolume(min(1, max(0.05, vel)) * 1.5)
		pl.Play()
		v.players = append(v.players, pl)
	}
	e.sounding[k] = v
}

// NoteOff lets midi go; with the pedal down it rings until the pedal lifts.
func (e *Engine) NoteOff(midi, tag int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.noteOff(midi, tag)
}

func (e *Engine) noteOff(midi, tag int) {
	k := key{tag, midi}
	v := e.sounding[k]
	if v == nil {
		return
	}
	if e.pedal[tag] {
		e.held[k] = true
		return
	}
	delete(e.sounding, k)
	damp(v)
}

// Pedal presses or lifts the sustain pedal of tag's notes.
func (e *Engine) Pedal(down bool, tag int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pedal[tag] = down
	if down {
		return
	}
	for k := range e.held {
		if k.tag != tag {
			continue
		}
		delete(e.held, k)
		if v := e.sounding[k]; v != nil {
			delete(e.sounding, k)
			damp(v)
		}
	}
}

// damp releases a voice as a damper falls: low strings ring a little longer,
// the undamped top keeps ringing.
func damp(v *voice) {
	if v.midi >= undampedFrom {
		release(v, 0.8, 1500*time.Millisecond)
		return
	}
	release(v, 0.06+0.22*max(0, float64(72-v.midi)/51), 0)
}

// release fades a voice out exponentially with time constant tau seconds
// after hold, then closes it.
func release(v *voice, tau float64, hold time.Duration) {
	go func() {
		if hold > 0 {
			time.Sleep(hold)
		}
		const step = 10 * time.Millisecond
		f := math.Exp(-step.Seconds() / tau)
		start := make([]float64, len(v.players))
		for i, p := range v.players {
			start[i] = p.Volume()
		}
		g := 1.0
		for g > 0.001 {
			g *= f
			for i, p := range v.players {
				p.SetVolume(start[i] * g)
			}
			time.Sleep(step)
		}
		for _, p := range v.players {
			p.Close()
		}
	}()
}

// NoteAt starts midi heard at host-clock nanos at, and lets it go at off.
func (e *Engine) NoteAt(midi, velocity int, at, off int64, tag int) {
	e.mu.Lock()
	gen := e.gen[tag]
	e.mu.Unlock()
	e.at(at, gen, tag, func() { e.noteOn(midi, velocity, tag) })
	e.at(max(off, at+1), gen, tag, func() { e.noteOff(midi, tag) })
}

func (e *Engine) at(t int64, gen, tag int, f func()) {
	d := time.Duration(t-hostclock.Now()) - Lead
	run := func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.gen[tag] == gen {
			f()
		}
	}
	if d <= 0 {
		run()
		return
	}
	time.AfterFunc(d, run)
}

// Cancel drops tag's scheduled notes and silences what it plays.
func (e *Engine) Cancel(tag int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.gen[tag]++
	e.pedal[tag] = false
	for k, v := range e.sounding {
		if k.tag == tag {
			delete(e.sounding, k)
			delete(e.held, k)
			release(v, fastRelease, 0)
		}
	}
}

// AllOff silences every note.
func (e *Engine) AllOff() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, v := range e.sounding {
		delete(e.sounding, k)
		release(v, fastRelease, 0)
	}
	clear(e.held)
}

// Play plays midis for durationMs; with stepMs > 0 one after another.
func (e *Engine) Play(midis []int, durationMs, stepMs float64) {
	now := hostclock.Now() + int64(Lead)
	for i, m := range midis {
		on := now + int64(float64(i)*stepMs*1e6)
		e.NoteAt(m, 90, on, on+int64(durationMs*1e6), TagApp)
	}
}
