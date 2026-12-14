package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/content"
	"github.com/nimrc/piano-practice-desktop/internal/engrave"
	"github.com/nimrc/piano-practice-desktop/internal/hostclock"
	"github.com/nimrc/piano-practice-desktop/internal/input"
	"github.com/nimrc/piano-practice-desktop/internal/store"
)

func newTestApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	font, err := content.FS.ReadFile("fonts/Bravura.otf")
	if err != nil {
		t.Fatal(err)
	}
	if err := ui.RegisterFont(font, engrave.Family); err != nil {
		t.Fatal(err)
	}
	a := New(store.New(t.TempDir()))
	tt := ui.NewTester(a.View, 1320, 880)
	t.Cleanup(tt.Close)
	tt.Frame()
	return a, tt
}

func emit(a *App, midi int, on bool) {
	k := input.NoteOff
	if on {
		k = input.NoteOn
	}
	a.Hub.Emit(input.Event{Kind: k, Midi: midi, Velocity: 80, Time: hostclock.Now(), Source: input.FromMIDI})
}

// The sidebar reaches every page, and each page shows its own controls.
func TestPagesFromSidebar(t *testing.T) {
	a, tt := newTestApp(t)
	for _, c := range []struct{ item, text string }{
		{"实时", "延音踏板"},
		{"识谱", "识谱选项"},
		{"音程", "音程选项"},
		{"节拍器", "打拍测速"},
		{"课程总览，已过关 0 / 200", "继续练习"},
	} {
		if err := tt.Click(c.item); err != nil {
			t.Fatalf("click %s: %v", c.item, err)
		}
		tt.Frame()
		if !tt.HasText(c.text) {
			t.Errorf("%s: %q not shown", c.item, c.text)
		}
	}
	if err := tt.Click("继续练习"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Page.Peek() != PageScore || a.Piece.Peek() == nil || a.Piece.Peek().Book != "beyer" {
		t.Fatalf("继续练习 opened page %v piece %+v", a.Page.Peek(), a.Piece.Peek())
	}
}

// 实时 names the chord being held.
func TestLiveNamesChord(t *testing.T) {
	a, tt := newTestApp(t)
	a.Page.Set(PageLive)
	tt.Frame()
	for _, m := range []int{60, 64, 67} {
		emit(a, m, true)
	}
	tt.Frame()
	if !tt.HasText("C 大三和弦") {
		t.Fatalf("chord not named; texts: %v", strings.Join(tt.Texts(), " | "))
	}
}

// 跟弹 in wait mode follows the keys and scores the pass.
func TestScoreWaitPass(t *testing.T) {
	a, tt := newTestApp(t)
	b := a.BuiltIns[0]
	a.SetPiece(a.BuiltInPiece(b))
	a.Page.Set(PageScore)
	tt.Frame()
	m := a.scoreModel
	if m == nil || m.loaded == nil {
		t.Fatal("score not loaded")
	}
	for _, st := range m.loaded.Score.Steps {
		for k := range m.loaded.Score.Expected(st, m.hands()) {
			emit(a, k, true)
			emit(a, k, false)
		}
	}
	tt.Frame()
	if m.lastResult == nil || m.lastResult.Pitch != 100 {
		t.Fatalf("result %+v", m.lastResult)
	}
	if got := len(a.Store.Piece(a.Piece.Peek().Key).Attempts); got != 1 {
		t.Fatalf("%d attempts saved", got)
	}
	if !tt.HasText("总分") {
		t.Fatal("result figures not shown")
	}
}

// 慢速 is quarter note 60 and 原速 the piece's own tempo, never rewritten.
func TestTempoToggle(t *testing.T) {
	a, tt := newTestApp(t)
	a.Page.Set(PageScore)
	if !a.OpenCourse("beyer", 0) {
		t.Fatal("cannot open beyer 0")
	}
	tt.Frame()
	m := a.scoreModel
	slow, target := m.scale().Slow, m.targetBpm()
	if m.bpm() != slow {
		t.Fatalf("opens at %d, want 慢速 %d", m.bpm(), slow)
	}
	a.Actions["tempo"]()
	if m.bpm() != target || target != a.Piece.Peek().QuarterBpm*m.beatUnit()/4 {
		t.Fatalf("原速 %d, target %d, piece %d", m.bpm(), target, a.Piece.Peek().QuarterBpm)
	}
}

// The computer's keyboard plays from C4, even with the sidebar focused.
func TestMusicalTyping(t *testing.T) {
	a, tt := newTestApp(t)
	var got []int
	a.Hub.Subscribe(func(e input.Event) {
		if e.Kind == input.NoteOn {
			got = append(got, e.Midi)
		}
	})
	if err := tt.Click("实时"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []ui.Key{ui.KeyA, ui.KeyE, ui.KeyG} {
		tt.Key(0, k)
	}
	if fmt.Sprint(got) != "[60 63 67]" {
		t.Fatalf("played %v", got)
	}
}

// During 示范 only its own button reads 停止示范; the primary button still
// starts practice, ending the demo.
func TestDemoToolbar(t *testing.T) {
	a, tt := newTestApp(t)
	a.Page.Set(PageScore)
	if !a.OpenCourse("beyer", 0) {
		t.Fatal("cannot open beyer 0")
	}
	tt.Frame()
	m := a.scoreModel
	if err := tt.Click("示范"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m.act != demo {
		t.Fatalf("activity %v, want demo", m.act)
	}
	stops := 0
	for _, s := range tt.Texts() {
		if s == "停止示范" {
			stops++
		}
	}
	if stops != 1 || !tt.HasText("从头开始") {
		t.Fatalf("%d 停止示范; texts: %v", stops, strings.Join(tt.Texts(), " | "))
	}
	from := m.cursor
	time.Sleep(1500 * time.Millisecond)
	tt.Frame()
	if m.cursor == from {
		t.Errorf("demo cursor did not move from step %d", from)
	}
	if err := tt.Click("从头开始"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m.act == demo || tt.HasText("停止示范") {
		t.Fatalf("still demo after 从头开始: activity %v", m.act)
	}
}

// 起始速度 moves 慢速; 原速 stays the piece's own tempo.
func TestStartTempo(t *testing.T) {
	a, tt := newTestApp(t)
	a.UpdateSettings(func(x *store.Settings) { x.StartBpm = 72 })
	a.Page.Set(PageScore)
	if !a.OpenCourse("beyer", 3) {
		t.Fatal("cannot open beyer 3")
	}
	tt.Frame()
	m := a.scoreModel
	target := a.Piece.Peek().QuarterBpm * m.beatUnit() / 4
	if want := min(72*m.beatUnit()/4, target); m.bpm() != want || m.targetBpm() != target {
		t.Fatalf("opens at %d (原速 %d), want %d (原速 %d)", m.bpm(), m.targetBpm(), want, target)
	}
	a.UpdateSettings(func(x *store.Settings) { x.StartBpm = 60 })
	tt.Frame()
	if want := min(60*m.beatUnit()/4, target); m.bpm() != want {
		t.Fatalf("after 起始速度 60: %d, want %d", m.bpm(), want)
	}
}

// A search that finds nothing says so.
func TestSearchEmpty(t *testing.T) {
	a, tt := newTestApp(t)
	a.Query.Set("zzzz")
	tt.Frame()
	if !tt.HasText("没有找到曲目") {
		t.Fatal("no empty state")
	}
	a.Query.Set("小星星")
	tt.Frame()
	if tt.HasText("没有找到曲目") {
		t.Fatal("empty state with a match")
	}
}
