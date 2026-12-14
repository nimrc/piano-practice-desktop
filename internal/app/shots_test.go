package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/nimrc/piano-practice-desktop/internal/store"
)

// TestShots renders every page offscreen, at the default and the minimum
// window size, light and dark, into $PIANO_SHOTS: a quick look at layout
// without launching the app.
func TestShots(t *testing.T) {
	dir := os.Getenv("PIANO_SHOTS")
	if dir == "" {
		t.Skip("set PIANO_SHOTS to a directory")
	}
	pages := []struct {
		name string
		page Page
	}{{"live", PageLive}, {"sight", PageSight}, {"score", PageScore}, {"course", PageCourse}, {"interval", PageInterval}, {"metronome", PageMetronome}}
	for _, size := range []struct {
		name string
		w, h float32
	}{{"default", 1320, 880}, {"min", 980, 640}} {
		for _, dark := range []bool{false, true} {
			a, tt := newTestApp(t)
			tt.Resize(size.w, size.h)
			if dark {
				a.UpdateSettings(func(x *store.Settings) { x.Appearance = store.Dark })
			}
			a.OpenCourse("beyer", 3)
			for _, p := range pages {
				a.Page.Set(p.page)
				tt.Frame()
				tt.Frame()
				name := p.name + "-" + size.name
				if dark {
					name += "-dark"
				}
				f, err := os.Create(filepath.Join(dir, name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
		}
	}
}
