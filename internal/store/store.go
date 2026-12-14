// Package store keeps settings, practice records, course progress and
// imported scores as JSON files under the app's data directory.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nimrc/piano-practice-desktop/internal/course"
	"github.com/nimrc/piano-practice-desktop/internal/music"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
)

const (
	MaxAttempts    = 200
	KeepRecordings = 10
	importPrefix   = "import:"
)

type Appearance string

const (
	System Appearance = "SYSTEM"
	Light  Appearance = "LIGHT"
	Dark   Appearance = "DARK"
)

func (a Appearance) Zh() string {
	switch a {
	case Light:
		return "浅色"
	case Dark:
		return "深色"
	}
	return "跟随系统"
}

type Settings struct {
	Naming        music.Naming
	Appearance    Appearance
	PreferFlat    bool
	MonitorInput  bool // play MIDI input through the app, for keyboards without speakers
	ShowLandmarks bool
	AutoSpeedUp   bool
	LadderScore   int
	OtherVolume   int
	OtherMuted    bool
	TeacherVolume int
	TeacherMuted  bool
	ShowTeacher   bool
	ShowHands     bool
	HandsPlace    HandsPlace
	Pass          course.Criteria
	ScoreZoom     int
	Tolerance     practice.Tolerance
	StartBpm      int // 起始速度: 慢速 as quarter notes a minute
	CheckDuration bool
	Book          string
}

// HandsPlace is where the robot hands window sits over the score: X and Y
// from 0 to 1 across the room it has, Dock -1 / 1 tucked into the left or
// right edge.
type HandsPlace struct {
	X, Y float32
	Dock int
}

func DefaultSettings() Settings {
	return Settings{
		Appearance: System, ShowLandmarks: true, AutoSpeedUp: true, LadderScore: 90,
		OtherVolume: 80, TeacherVolume: 70, ShowTeacher: true, ShowHands: true, HandsPlace: HandsPlace{X: 1, Y: 1},
		Pass: course.DefaultCriteria(), ScoreZoom: 100, Tolerance: practice.Standard, StartBpm: practice.SlowQuarterBpm, Book: "beyer",
	}
}

func (s Settings) Mix() practice.Mix {
	m := practice.Mix{Student: 1, OtherHand: float64(s.OtherVolume) / 100, Teacher: float64(s.TeacherVolume) / 100}
	if s.OtherMuted {
		m.OtherHand = 0
	}
	if s.TeacherMuted {
		m.Teacher = 0
	}
	return m
}

// Import is a user-imported MusicXML score.
type Import struct {
	Key        string
	Name       string
	AddedAt    int64
	QuarterBpm int
}

// Stats are practice metrics across all pieces.
type Stats struct {
	TodayAttempts, TodayMinutes, StreakDays, TotalDays, TotalHits int
}

type Store struct {
	dir     string
	mu      sync.Mutex
	pieces  map[string]course.Record
	courses map[string]course.State
	imports []Import
	loaded  bool
}

func New(dir string) *Store {
	return &Store{dir: dir, pieces: map[string]course.Record{}, courses: map[string]course.State{}}
}

// Dir is the default data directory.
func Dir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "com.nimrc.piano.desktop")
}

func NowMs() int64 { return time.Now().UnixMilli() }

func (s *Store) read(name string, v any) bool {
	b, err := os.ReadFile(filepath.Join(s.dir, name))
	return err == nil && json.Unmarshal(b, v) == nil
}

func (s *Store) write(name string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	writeAtomic(filepath.Join(s.dir, name), b)
}

func writeAtomic(path string, b []byte) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

func (s *Store) Settings() Settings {
	st := DefaultSettings()
	s.read("settings.json", &st)
	st.ScoreZoom = min(140, max(80, st.ScoreZoom))
	return st
}

func (s *Store) SaveSettings(st Settings) { s.write("settings.json", st) }

func fileOf(key string) string {
	var b strings.Builder
	for _, r := range key {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return filepath.Join("practice", b.String()+".json")
}

func (s *Store) Piece(key string) course.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.piece(key)
}

func (s *Store) piece(key string) course.Record {
	if r, ok := s.pieces[key]; ok {
		return r
	}
	var r course.Record
	s.read(fileOf(key), &r)
	s.pieces[key] = r
	return r
}

func (s *Store) put(key string, r course.Record) course.Record {
	s.pieces[key] = r
	s.write(fileOf(key), r)
	return r
}

// AddAttempt appends a pass; only the newest KeepRecordings keep their recording.
func (s *Store) AddAttempt(key string, a course.Attempt) course.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.piece(key)
	all := append(slices.Clone(r.Attempts), a)
	if len(all) > MaxAttempts {
		all = all[len(all)-MaxAttempts:]
	}
	for i := range all[:max(0, len(all)-KeepRecordings)] {
		all[i].Recording = nil
	}
	r.Attempts = all
	return s.put(key, r)
}

func (s *Store) SetTempoPercent(key string, p float64) course.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.piece(key)
	r.TempoPercent = &p
	return s.put(key, r)
}

func (s *Store) Course(book string) course.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.courses[book]; ok {
		return c
	}
	c := course.State{LearnedThrough: -1}
	s.read("course-"+book+".json", &c)
	s.courses[book] = c
	return c
}

func (s *Store) SaveCourse(book string, c course.State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.courses[book] = c
	s.write("course-"+book+".json", c)
}

// Stats counts today's passes and minutes, the streak of days practised and
// every note hit.
func (s *Store) Stats(now time.Time) Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, _ := os.ReadDir(filepath.Join(s.dir, "practice"))
	byFile := map[string]course.Record{}
	for k, r := range s.pieces {
		byFile[fileOf(k)] = r
	}
	for _, e := range entries {
		name := filepath.Join("practice", e.Name())
		if _, ok := byFile[name]; ok || !strings.HasSuffix(name, ".json") {
			continue
		}
		var r course.Record
		if s.read(name, &r) {
			byFile[name] = r
		}
	}
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	}
	today := day(now)
	active := map[time.Time]bool{}
	var st Stats
	var todayMs int64
	for _, r := range byFile {
		for _, a := range r.Attempts {
			st.TotalHits += a.Result.Hits
			d := day(time.UnixMilli(a.At).In(now.Location()))
			active[d] = true
			if d.Equal(today) {
				st.TodayAttempts++
				var rec int64
				if n := len(a.Recording); n > 0 {
					rec = a.Recording[n-1].TimeMs
				}
				if rec > 0 {
					todayMs += rec
				} else {
					todayMs += max(15_000, int64(a.Result.Expected)*1000)
				}
			}
		}
	}
	if st.TodayAttempts > 0 {
		st.TodayMinutes = max(1, int((todayMs+59_999)/60_000))
	}
	st.TotalDays = len(active)
	cursor := today
	if !active[cursor] {
		cursor = today.AddDate(0, 0, -1)
	}
	for active[cursor] {
		st.StreakDays++
		cursor = cursor.AddDate(0, 0, -1)
	}
	return st
}

func (s *Store) loadImports() {
	if !s.loaded {
		s.read("imports.json", &s.imports)
		s.loaded = true
	}
}

// ImportScore keeps a MusicXML score, keyed by its content.
func (s *Store) ImportScore(name, xml string, quarterBpm int) Import {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadImports()
	sum := sha256.Sum256([]byte(xml))
	id := hex.EncodeToString(sum[:])[:12]
	im := Import{Key: importPrefix + id, Name: name, AddedAt: NowMs(), QuarterBpm: quarterBpm}
	s.imports = slices.DeleteFunc(s.imports, func(x Import) bool { return x.Key == im.Key })
	s.imports = append([]Import{im}, s.imports...)
	writeAtomic(filepath.Join(s.dir, "imports", id+".musicxml"), []byte(xml))
	s.write("imports.json", s.imports)
	return im
}

func (s *Store) Imports() []Import {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadImports()
	out := slices.Clone(s.imports)
	slices.SortStableFunc(out, func(a, b Import) int { return int(b.AddedAt - a.AddedAt) })
	return out
}

func importFile(key string) (string, bool) {
	id, ok := strings.CutPrefix(key, importPrefix)
	if !ok || id == "" || strings.ContainsAny(id, "/\\.") {
		return "", false
	}
	return filepath.Join("imports", id+".musicxml"), true
}

func (s *Store) ImportedXML(key string) (string, bool) {
	f, ok := importFile(key)
	if !ok {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(s.dir, f))
	return string(b), err == nil
}

func (s *Store) RenameImport(key, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadImports()
	for i := range s.imports {
		if s.imports[i].Key == key {
			s.imports[i].Name = name
		}
	}
	s.write("imports.json", s.imports)
}

func (s *Store) DeleteImport(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadImports()
	s.imports = slices.DeleteFunc(s.imports, func(x Import) bool { return x.Key == key })
	if f, ok := importFile(key); ok {
		_ = os.Remove(filepath.Join(s.dir, f))
	}
	s.write("imports.json", s.imports)
}

type session struct{ LastOpened string }

func (s *Store) LastOpened() string {
	var se session
	s.read("session.json", &se)
	return se.LastOpened
}

func (s *Store) SetLastOpened(key string) { s.write("session.json", session{key}) }

// Prefs reads a page's own preferences (prefs-<name>.json) into v; false
// when there are none yet.
func (s *Store) Prefs(name string, v any) bool { return s.read("prefs-"+name+".json", v) }

// SavePrefs saves a page's preferences.
func (s *Store) SavePrefs(name string, v any) { s.write("prefs-"+name+".json", v) }
