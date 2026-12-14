package sound

import (
	"math"
	"testing"
	"time"

	"github.com/nimrc/piano-practice-desktop/content"
)

func TestSamples(t *testing.T) {
	start := time.Now()
	s, err := LoadSamples(content.FS, "piano")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("loaded in %v", time.Since(start))
	if len(s.Layers) != 2 || s.Layers[0].Velocity > s.Layers[1].Velocity {
		t.Fatalf("layers %+v", len(s.Layers))
	}
	soft := s.Pick(60, 0.1)
	if len(soft) != 1 || soft[0].Zone.PCM == nil || soft[0].Zone.Lo > 60 || soft[0].Zone.Hi < 60 {
		t.Errorf("soft %+v", soft)
	}
	mid := s.Pick(61, 0.5)
	if len(mid) != 2 || math.Abs(mid[0].Gain*mid[0].Gain+mid[1].Gain*mid[1].Gain-1) > 1e-9 {
		t.Errorf("crossfade %+v", mid)
	}
	p := s.Pick(108, 1)[0]
	if want := math.Pow(2, float64(108-p.Zone.Root)/12); math.Abs(p.Speed-want) > 1e-9 {
		t.Errorf("speed %v want %v", p.Speed, want)
	}
}

// Soft notes are darker: less of a high tone gets through.
func TestVelocityLowpass(t *testing.T) {
	const rate = 44100
	z := &Zone{Rate: rate, PCM: make([]float32, rate/10)}
	for i := range z.PCM {
		z.PCM[i] = float32(math.Sin(2 * math.Pi * 8000 * float64(i) / rate))
	}
	peak := func(vel float64) float32 {
		buf := make([]float32, len(z.PCM))
		n, _ := newLowpass(z, 1, vel).Read(buf)
		var p float32
		for _, x := range buf[n/2 : n] {
			p = max(p, x)
		}
		return p
	}
	soft, loud := peak(0.15), peak(1)
	if !(soft < 0.3 && loud > 0.6) {
		t.Errorf("8 kHz through: soft %.2f, loud %.2f", soft, loud)
	}
}

func TestClicksOnExactFrames(t *testing.T) {
	c := &clicks{lead: 100, framesPerBeat: metroRate / 2, beatsPerBar: 3, accent: true}
	buf := make([]float32, metroRate*2)
	c.Read(buf)
	onsets := []int{}
	for i := 1; i < len(buf); i++ {
		if buf[i-1] == 0 && buf[i] != 0 {
			onsets = append(onsets, i-1)
		}
	}
	if len(onsets) != 4 || onsets[0] != 100 || onsets[1] != 100+metroRate/2 {
		t.Fatalf("onsets %v", onsets)
	}
	peak := func(from int) float32 {
		m := float32(0)
		for _, v := range buf[from : from+400] {
			m = max(m, v)
		}
		return m
	}
	if peak(onsets[0]) <= peak(onsets[1]) || peak(onsets[3]) <= peak(onsets[2]) {
		t.Error("accent on the downbeat")
	}
}

func TestMetronomeClock(t *testing.T) {
	e := NewEngine()
	e.Muted = true
	e.StartMetronome(120, 4, true, nil)
	b0, _ := e.BeatAt(e.metro.start)
	at, _ := e.HostAtBeat(3)
	if b0 != 0 || at-e.metro.start != 1_500_000_000 {
		t.Errorf("beat0 %v beat3 at +%d", b0, at-e.metro.start)
	}
	e.UpdateMetronome(60, 4, true)
	m := e.metro
	if next, _ := e.BeatAt(m.start); next != float64(m.first) || m.first < 0 {
		t.Errorf("re-anchored at beat %d", m.first)
	}
	e.StopMetronome()
	if _, ok := e.BeatAt(0); ok {
		t.Error("stopped")
	}
}
