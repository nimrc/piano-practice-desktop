package engrave

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/content"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

func load(t *testing.T, path string) *score.Sheet {
	t.Helper()
	b, err := content.FS.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text, err := score.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	sh, err := score.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return sh
}

func TestLayoutGeometry(t *testing.T) {
	sh := load(t, "scores/beyer/012.musicxml")
	e := Layout(sh, Options{Width: 900, Space: 8, ShowTeacher: true})
	if len(e.Systems) == 0 || e.Height <= 0 {
		t.Fatal("no systems")
	}
	seen := map[int]bool{}
	for _, s := range e.Systems {
		for _, m := range s.Measures {
			seen[m.Index] = true
			if m.X1 > 900 || m.X0 >= m.X1 {
				t.Errorf("measure %d at %v..%v", m.Index, m.X0, m.X1)
			}
		}
	}
	if len(seen) != len(sh.Parts[0].Measures) {
		t.Errorf("%d of %d measures laid out", len(seen), len(sh.Parts[0].Measures))
	}
	r, ok := e.Cursor(0, 0)
	if !ok {
		t.Fatal("cursor")
	}
	if m, ok := e.MeasureAt(r.X+r.W/2, r.Y+r.H/2); !ok || m != 0 {
		t.Errorf("measure at cursor %d", m)
	}
}

// RENDER=dir go test -run TestRender ./internal/engrave writes PNGs to look at.
func TestRender(t *testing.T) {
	dir := os.Getenv("RENDER")
	if dir == "" {
		t.Skip("set RENDER to a directory")
	}
	font, _ := content.FS.ReadFile("fonts/Bravura.otf")
	if err := ui.RegisterFont(font, Family); err != nil {
		t.Fatal(err)
	}
	files := []string{"scores/beyer/012.musicxml", "scores/twinkle.musicxml", "scores/the-entertainer.musicxml", "scores/minuet-in-g.musicxml"}
	if f := os.Getenv("FILES"); f != "" {
		files = filepath.SplitList(f)
	}
	for _, f := range files {
		sh := load(t, f)
		const w = 1000
		e := Layout(sh, Options{Width: w, Space: 8, ShowTeacher: true, Title: true})
		img := ui.Render(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, s.RGB(255, 255, 255), 0)
				e.Draw(p, 0, 0, r, Paint{Ink: s.RGB(20, 20, 20)})
			})
		}, w, int(min(e.Height, 1600)), 2)
		out, _ := os.Create(filepath.Join(dir, filepath.Base(f)+".png"))
		png.Encode(out, img)
		out.Close()
	}
}
