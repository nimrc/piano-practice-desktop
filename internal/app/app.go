// Package app is the windows: a sidebar of pages and pieces over the shared
// MIDI input, audio, settings and practice store, and the Settings window.
package app

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/content"
	"github.com/nimrc/piano-practice-desktop/internal/course"
	"github.com/nimrc/piano-practice-desktop/internal/hostclock"
	"github.com/nimrc/piano-practice-desktop/internal/input"
	"github.com/nimrc/piano-practice-desktop/internal/music"
	"github.com/nimrc/piano-practice-desktop/internal/score"
	"github.com/nimrc/piano-practice-desktop/internal/sound"
	"github.com/nimrc/piano-practice-desktop/internal/store"
	"github.com/nimrc/piano-practice-desktop/modules/midi"
)

type Page int

const (
	PageLive Page = iota
	PageSight
	PageScore
	PageCourse
	PageInterval
	PageMetronome
)

var Pages = []Page{PageLive, PageSight, PageScore, PageCourse, PageInterval, PageMetronome}

func (p Page) Zh() string {
	return [...]string{"实时", "识谱", "跟弹", "教程", "音程", "节拍器"}[p]
}

func (p Page) Glyph() string {
	return [...]string{"♪", "♩", "♫", "▤", "⇅", "◭"}[p]
}

type MidiStatus int

const (
	MidiNoDevice MidiStatus = iota
	MidiConnecting
	MidiConnected
	MidiLost
	MidiUnsupported
)

type MidiState struct {
	Devices   []midi.Device
	Connected *midi.Device
	Status    MidiStatus
	Lost      string
	Err       string
}

func (m MidiState) CanSend() bool { return m.Connected != nil && m.Connected.Inputs > 0 }

// Piece is a score open in 跟弹.
type Piece struct {
	Key        string
	Name       string
	XML        string
	QuarterBpm int
	Hand       *score.Hand // every student note is for this hand
	Book       string      // course book, "" for none
	Index      int
}

type BuiltIn struct {
	File  string `json:"file"`
	Title string `json:"title"`
	Zh    string `json:"zh"`
	Bpm   int    `json:"bpm"`
}

type App struct {
	c        *ui.Context
	Store    *store.Store
	Settings *ui.Signal[store.Settings]
	Hub      input.Hub
	Sounding *ui.Signal[[]int]
	Pedal    *ui.Signal[bool]
	Engine   *sound.Engine
	Midi     *ui.Signal[MidiState]
	Page     *ui.Signal[Page]
	Piece    *ui.Signal[*Piece]
	Book     *ui.Signal[string]
	Version  *ui.Signal[int] // bumped when practice records change

	client   midi.Client
	midiOff  int64 // host clock minus CoreMIDI's
	dec      input.Decoder
	loopMu   sync.Mutex
	loop     input.Loopback
	sentMu   sync.Mutex
	sent     map[int]bool
	books    map[string][]course.Entry
	BuiltIns []BuiltIn

	scoreModel   *scoreModel
	SidebarShown *ui.Signal[bool]
	Query        *ui.Signal[string] // the sidebar's search
	searchEl     ui.Element
	settingsWin  *mygo.Window
	// OnSpace is the shown page's Space: start or stop.
	OnSpace func()
	// Actions are the shown page's menu commands, by id.
	Actions map[string]func()
	// pendingFiles were opened before the window was up.
	pendingFiles []string
	octave       int // of musical typing
	keysDown     map[ui.Key]int
}

func New(st *store.Store) *App {
	a := &App{Store: st, Engine: sound.NewEngine(), books: map[string][]course.Entry{}, sent: map[int]bool{}}
	set := st.Settings()
	a.Settings = ui.NewSignal(set)
	a.Sounding = ui.NewSignalFunc[[]int](nil, slices.Equal)
	a.Pedal = ui.NewSignal(false)
	a.Midi = ui.NewSignalFunc(MidiState{}, func(x, y MidiState) bool { return false })
	a.Page = ui.NewSignal(PageLive)
	a.Piece = ui.NewSignal[*Piece](nil)
	a.Book = ui.NewSignal(set.Book)
	a.Version = ui.NewSignal(0)
	a.SidebarShown = ui.NewSignal(true)
	a.Query = ui.NewSignal("")
	a.Actions = map[string]func(){}
	a.octave, a.keysDown = 4, map[ui.Key]int{}
	a.Hub.OnChange = func(s []int, pedal bool) {
		a.Sounding.Set(s)
		a.Pedal.Set(pedal)
	}
	if b, err := content.FS.ReadFile("scores/index.json"); err == nil {
		_ = json.Unmarshal(b, &a.BuiltIns)
	}
	go func() {
		s, err := sound.LoadSamples(content.FS, "piano")
		if err != nil {
			log.Printf("piano samples unavailable, using the synth: %v", err)
			return
		}
		a.Engine.SetSamples(s)
	}()
	return a
}

// UpdateSettings changes and saves the settings.
func (a *App) UpdateSettings(f func(*store.Settings)) {
	s := a.Settings.Peek()
	f(&s)
	s.ScoreZoom = min(140, max(80, s.ScoreZoom))
	a.Settings.Set(s)
	a.Store.SaveSettings(s)
}

// Books are the built-in course books, then the imported packs.
func (a *App) Books() []course.Book {
	return append(append([]course.Book(nil), course.Books...), a.Store.Packs()...)
}

// BookOf is the book with id.
func (a *App) BookOf(id string) (course.Book, bool) {
	for _, b := range a.Books() {
		if b.ID == id {
			return b, true
		}
	}
	return course.Book{}, false
}

// Course is a book's entries.
func (a *App) Course(book string) []course.Entry {
	if e, ok := a.books[book]; ok {
		return e
	}
	var b []byte
	if _, builtin := course.BookByID(book); builtin {
		b, _ = content.FS.ReadFile("scores/" + book + "/index.json")
	} else {
		b = a.Store.PackIndex(book)
	}
	e := course.Parse(book, b)
	a.books[book] = e
	return e
}

func readScore(file string) (string, bool) {
	b, err := content.FS.ReadFile("scores/" + file)
	if err != nil {
		return "", false
	}
	x, err := score.Decode(b)
	return x, err == nil
}

// readCourseScore reads a score of book, built in or imported.
func (a *App) readCourseScore(book, file string) (string, bool) {
	if _, builtin := course.BookByID(book); builtin {
		return readScore(file)
	}
	b, ok := a.Store.PackScore(book, file)
	if !ok {
		return "", false
	}
	x, err := score.Decode(b)
	return x, err == nil
}

// ImportPack asks for a course pack (.zip) and opens its overview.
func (a *App) ImportPack() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "导入教程",
			Message: "选一个 .zip 压缩包，里面是这本教程的乐谱和目录（index.json）。",
			Filters: []mygo.FileFilter{{Name: "教程包", Extensions: []string{"zip"}}}})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		a.do(func() {
			var b course.Book
			if err == nil {
				b, err = a.Store.ImportPack(filepath.Base(paths[0]), data)
			}
			if err != nil {
				log.Printf("course pack import failed: %v", err)
				a.toast("这个压缩包里没找到能用的教程。")
				return
			}
			delete(a.books, b.ID)
			a.Version.Update(func(v int) int { return v + 1 })
			a.navigate("course:" + b.ID)
			a.toast("已导入教程：" + b.Zh)
		})
	}()
}

// DeletePack removes an imported book.
func (a *App) DeletePack(id string) {
	a.Store.DeletePack(id)
	delete(a.books, id)
	if a.Book.Peek() == id {
		a.navigate("course:" + course.Beyer.ID)
	}
	a.Version.Update(func(v int) int { return v + 1 })
}

// OpenCourse opens entry index of book in 跟弹.
func (a *App) OpenCourse(book string, index int) bool {
	es := a.Course(book)
	if index < 0 || index >= len(es) {
		return false
	}
	e := es[index]
	x, ok := a.readCourseScore(book, e.File)
	if !ok {
		return false
	}
	p := &Piece{Key: e.StoreKey(), Name: e.Label, XML: x, QuarterBpm: e.BPM, Book: book, Index: index}
	if h, ok := e.StudentHand(); ok {
		p.Hand = &h
	}
	a.SetPiece(p)
	st := a.Store.Course(book)
	st.LastOpened = e.ID
	a.Store.SaveCourse(book, st)
	a.Version.Update(func(v int) int { return v + 1 })
	return true
}

func (a *App) BuiltInPiece(b BuiltIn) *Piece {
	x, ok := readScore(b.File)
	if !ok {
		return nil
	}
	return &Piece{Key: "builtin:" + b.File, Name: b.Zh, XML: x, QuarterBpm: b.Bpm, Index: -1}
}

func (a *App) ImportedPiece(im store.Import) *Piece {
	x, ok := a.Store.ImportedXML(im.Key)
	if !ok {
		return nil
	}
	return &Piece{Key: im.Key, Name: im.Name, XML: x, QuarterBpm: im.QuarterBpm, Index: -1}
}

func (a *App) SetPiece(p *Piece) {
	a.Piece.Set(p)
	a.Store.SetLastOpened(p.Key)
}

// SavedPiece is the piece open when the app last closed.
func (a *App) SavedPiece() *Piece {
	key := a.Store.LastOpened()
	if key == "" {
		return nil
	}
	for _, im := range a.Store.Imports() {
		if im.Key == key {
			return a.ImportedPiece(im)
		}
	}
	for _, b := range a.BuiltIns {
		if "builtin:"+b.File == key {
			return a.BuiltInPiece(b)
		}
	}
	for _, b := range a.Books() {
		for i, e := range a.Course(b.ID) {
			if e.StoreKey() == key {
				x, ok := a.readCourseScore(b.ID, e.File)
				if !ok {
					return nil
				}
				p := &Piece{Key: key, Name: e.Label, XML: x, QuarterBpm: e.BPM, Book: b.ID, Index: i}
				if h, ok := e.StudentHand(); ok {
					p.Hand = &h
				}
				return p
			}
		}
	}
	return nil
}

// MIDI.

func (a *App) startMidi(c *ui.Context) {
	cl, err := midi.NewClient()
	if err != nil {
		log.Printf("CoreMIDI unavailable: %v", err)
		a.Midi.Set(MidiState{Status: MidiUnsupported})
		return
	}
	a.client = cl
	t0 := hostclock.Now()
	m := cl.Now()
	t1 := hostclock.Now()
	a.midiOff = (t0+t1)/2 - m
	a.dec.Loopback = &a.loop
	cl.Listen(func(p midi.Packet) {
		data, t := p.Data, p.Time+a.midiOff
		c.Post(func() { a.onMidi(data, t) })
	})
	cl.OnSetupChange(func() { c.Post(a.devicesChanged) })
	a.devicesChanged()
}

func (a *App) onMidi(data []byte, t int64) {
	a.loopMu.Lock()
	var evs []input.Event
	a.dec.Feed(data, t, func(e input.Event) { evs = append(evs, e) })
	a.loopMu.Unlock()
	mon := a.Settings.Peek().MonitorInput
	for _, e := range evs {
		a.Hub.Emit(e)
		if !mon {
			continue
		}
		switch e.Kind {
		case input.NoteOn:
			a.Engine.NoteOn(e.Midi, e.Velocity, sound.TagKeys)
		case input.NoteOff:
			a.Engine.NoteOff(e.Midi, sound.TagKeys)
		case input.Pedal:
			a.Engine.Pedal(e.Down, sound.TagKeys)
		}
	}
}

func rank(t string) int {
	switch t {
	case "usb":
		return 0
	case "bluetooth":
		return 1
	}
	return 2
}

func (a *App) devicesChanged() {
	st := a.Midi.Peek()
	st.Devices = a.client.Devices()
	if st.Connected != nil {
		var fresh *midi.Device
		for i := range st.Devices {
			if st.Devices[i].ID == st.Connected.ID {
				fresh = &st.Devices[i]
			}
		}
		if fresh == nil {
			_ = a.client.Connect(0)
			// Keys held on the lost device never send their note-offs.
			a.Hub.Reset()
			a.Engine.AllOff()
			name := st.Connected.Name
			st.Connected, st.Status, st.Lost = nil, MidiLost, name
			a.Midi.Set(st)
			a.toast(name + " 已断开，插回后会自动重连")
		} else {
			st.Connected = fresh
			a.Midi.Set(st)
			return
		}
	}
	a.Midi.Set(st)
	a.autoConnect()
}

func (a *App) autoConnect() {
	st := a.Midi.Peek()
	var best *midi.Device
	for i := range st.Devices {
		d := &st.Devices[i]
		if d.Outputs == 0 || d.Name == "Network Session 1" {
			continue
		}
		if best == nil || rank(d.Transport) < rank(best.Transport) {
			best = d
		}
	}
	if best != nil {
		a.Connect(best.ID)
	}
}

// Connect switches to the device with id.
func (a *App) Connect(id int32) {
	st := a.Midi.Peek()
	var d *midi.Device
	for i := range st.Devices {
		if st.Devices[i].ID == id {
			dd := st.Devices[i]
			d = &dd
		}
	}
	if d == nil || a.client == nil {
		return
	}
	st.Err = ""
	if err := a.client.Connect(id); err != nil {
		st.Connected, st.Status = nil, MidiNoDevice
		if d.Outputs == 0 {
			st.Err = d.Name + " 没有送出琴键信号，换一台试试。"
		} else {
			st.Err = "连不上 " + d.Name + "，拔掉再插上试试。"
		}
		a.Midi.Set(st)
		return
	}
	st.Connected, st.Status, st.Lost = d, MidiConnected, ""
	a.Midi.Set(st)
	a.toast("已连接 " + d.Name)
}

func (a *App) toast(msg string) {
	if a.c != nil {
		a.c.Toast(msg)
	}
}

// Keys from the screen or the computer keyboard.

func (a *App) ScreenKeyDown(m int) {
	a.Hub.Emit(input.Event{Kind: input.NoteOn, Midi: m, Velocity: 90, Time: hostclock.Now(), Source: input.FromScreen})
	a.Engine.NoteOn(m, 90, sound.TagKeys)
}

func (a *App) ScreenKeyUp(m int) {
	a.Hub.Emit(input.Event{Kind: input.NoteOff, Midi: m, Time: hostclock.Now(), Source: input.FromScreen})
	a.Engine.NoteOff(m, sound.TagKeys)
}

// The app's own notes: on the keyboard when it takes MIDI, else the synth.

// Note plays midi heard from host time on to off.
func (a *App) Note(m, velocity int, on, off int64) {
	if a.client != nil && a.Midi.Peek().CanSend() {
		ch := byte(input.AppChannel)
		a.loopMu.Lock()
		a.loop.Record(m, on)
		a.loop.Record(m, off)
		a.loopMu.Unlock()
		a.sentMu.Lock()
		a.sent[m] = true
		a.sentMu.Unlock()
		_ = a.client.Send([]byte{0x90 | ch, byte(m & 0x7F), byte(min(127, max(1, velocity)))}, on-a.midiOff)
		_ = a.client.Send([]byte{0x80 | ch, byte(m & 0x7F), 0}, max(off, on+1)-a.midiOff)
		return
	}
	a.Engine.NoteAt(m, velocity, on, off, sound.TagApp)
}

// Reference plays midis now, one after another when stepMs > 0.
func (a *App) Reference(midis []int, durationMs, stepMs float64) {
	now := hostclock.Now() + int64(sound.Lead)
	for i, m := range midis {
		on := now + int64(float64(i)*stepMs*1e6)
		a.Note(m, 80, on, on+int64(durationMs*1e6))
	}
}

// StopAll drops what the app scheduled and silences it.
func (a *App) StopAll() {
	a.Engine.Cancel(sound.TagApp)
	if a.client != nil {
		a.client.Flush()
		a.sentMu.Lock()
		notes := a.sent
		a.sent = map[int]bool{}
		a.sentMu.Unlock()
		for m := range notes {
			_ = a.client.Send([]byte{0x80 | byte(input.AppChannel), byte(m), 0}, 0)
		}
	}
}

// noteLabel names midi with its octave, as the settings spell it.
func (a *App) noteLabel(midi int, set store.Settings) string {
	return music.FromMidi(midi, set.PreferFlat).Label(set.Naming, true)
}

type storeSettings = store.Settings

// every runs fn on the window's thread every period until it returns false
// or stop is called. Frames pause while the window is covered; practice
// timing must not.
func (a *App) every(period time.Duration, fn func() bool) (stop func()) {
	done := make(chan struct{})
	var once sync.Once
	stop = func() { once.Do(func() { close(done) }) }
	var pending atomic.Bool
	go func() {
		t := time.NewTicker(period)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if pending.Swap(true) {
					continue
				}
				a.c.Post(func() {
					pending.Store(false)
					select {
					case <-done:
						return
					default:
					}
					if !fn() {
						stop()
					}
				})
			}
		}
	}()
	return stop
}
