// Package sound is the app's audio: a sampled upright piano, a synth until
// the samples load, the metronome, and notes scheduled on the host clock.
package sound

import (
	"encoding/json"
	"io/fs"
	"math"
	"path"
	"slices"
	"sync"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aac"
)

// Zone is one recording, played for the keys Lo..Hi.
type Zone struct {
	Root, Cents, Lo, Hi int
	Sound               *audio.Sound
}

// Layer is a velocity layer; Velocity is its centre on 0..1.
type Layer struct {
	Velocity float64
	Zones    []Zone
}

// Part is one recording to play for a note, at Speed and scaled by Gain.
type Part struct {
	Zone  *Zone
	Speed float64
	Gain  float64
}

// Samples is a multisampled piano: velocity layers of mono recordings, one
// every two or three semitones; notes between are the nearest recording
// played faster or slower.
type Samples struct {
	Layers []Layer
	Gain   float64
}

type manifest struct {
	Gain   float64 `json:"gain"`
	Layers []struct {
		Centre  float64 `json:"centre"`
		Samples []struct {
			Root  int    `json:"root"`
			File  string `json:"file"`
			Cents int    `json:"cents"`
			Keys  []int  `json:"keys"`
		} `json:"samples"`
	} `json:"layers"`
}

// LoadSamples decodes dir/manifest.json and its recordings, a few at a time.
func LoadSamples(fsys fs.FS, dir string) (*Samples, error) {
	data, err := fs.ReadFile(fsys, path.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	s := &Samples{Gain: m.Gain}
	if s.Gain == 0 {
		s.Gain = 1
	}
	type job struct{ l, z int }
	var jobs []job
	var errOnce error
	var mu sync.Mutex
	for li, l := range m.Layers {
		layer := Layer{Velocity: l.Centre}
		for zi, z := range l.Samples {
			lo, hi := 0, 127
			if len(z.Keys) > 0 {
				lo, hi = z.Keys[0], z.Keys[len(z.Keys)-1]
			}
			layer.Zones = append(layer.Zones, Zone{Root: z.Root, Cents: z.Cents, Lo: lo, Hi: hi})
			jobs = append(jobs, job{li, zi})
		}
		s.Layers = append(s.Layers, layer)
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, j := range jobs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			b, err := fs.ReadFile(fsys, path.Join(dir, m.Layers[j.l].Samples[j.z].File))
			var snd *audio.Sound
			if err == nil {
				snd, err = audio.DecodeSound(b)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errOnce = err
				return
			}
			s.Layers[j.l].Zones[j.z].Sound = snd
		})
	}
	wg.Wait()
	if errOnce != nil {
		return nil, errOnce
	}
	slices.SortFunc(s.Layers, func(a, b Layer) int { return cmpF(a.Velocity, b.Velocity) })
	return s, nil
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// Pick is what to play for midi at velocity (0..1): the nearest layer, or an
// equal-power crossfade of the two around it.
func (s *Samples) Pick(midi int, velocity float64) []Part {
	if len(s.Layers) == 0 {
		return nil
	}
	lo, hi := &s.Layers[0], &s.Layers[len(s.Layers)-1]
	for i := range s.Layers {
		if s.Layers[i].Velocity <= velocity {
			lo = &s.Layers[i]
		}
	}
	for i := len(s.Layers) - 1; i >= 0; i-- {
		if s.Layers[i].Velocity >= velocity {
			hi = &s.Layers[i]
		}
	}
	type pair struct {
		l *Layer
		w float64
	}
	pairs := []pair{{lo, 1}}
	if lo.Velocity != hi.Velocity {
		u := (velocity - lo.Velocity) / (hi.Velocity - lo.Velocity)
		pairs = []pair{{lo, math.Cos(u * math.Pi / 2)}, {hi, math.Sin(u * math.Pi / 2)}}
	}
	var out []Part
	for _, p := range pairs {
		if p.w <= 0.02 {
			continue
		}
		var z *Zone
		for i := range p.l.Zones {
			if c := &p.l.Zones[i]; midi >= c.Lo && midi <= c.Hi {
				z = c
				break
			}
		}
		if z == nil {
			for i := range p.l.Zones {
				if c := &p.l.Zones[i]; z == nil || abs(c.Root-midi) < abs(z.Root-midi) {
					z = c
				}
			}
		}
		if z == nil || z.Sound == nil {
			continue
		}
		speed := math.Pow(2, (float64(midi-z.Root)-float64(z.Cents)/100)/12)
		out = append(out, Part{Zone: z, Speed: speed, Gain: p.w})
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// synthSound is a small additive tone for midi, played until the samples load.
func synthSound(midi int) *audio.Sound {
	const rate = 32000
	f := 440 * math.Pow(2, float64(midi-69)/12)
	dur := 1.6 - float64(midi-21)/88
	n := int(dur * rate)
	out := make([]float32, n)
	for i := range out {
		t := float64(i) / rate
		env := min(1, t/0.004) * math.Exp(-t/dur)
		w := 2 * math.Pi * f * t
		s := math.Sin(w) + 0.45*math.Sin(2*w)*math.Exp(-t/0.6) + 0.22*math.Sin(3*w)*math.Exp(-t/0.4) + 0.1*math.Sin(4*w)*math.Exp(-t/0.3)
		if r := n - i; r < rate/50 {
			env *= float64(r) / (rate / 50)
		}
		out[i] = float32(0.28 * env * s / 1.5)
	}
	return audio.NewSound(rate, 1, out)
}

var synthCache sync.Map // midi → *audio.Sound

func synth(midi int) *audio.Sound {
	if s, ok := synthCache.Load(midi); ok {
		return s.(*audio.Sound)
	}
	s, _ := synthCache.LoadOrStore(midi, synthSound(midi))
	return s.(*audio.Sound)
}
