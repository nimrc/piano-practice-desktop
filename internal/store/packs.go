package store

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/nimrc/piano-practice-desktop/internal/course"
)

// Course packs are imported .zip books: an index.json (the books' format)
// and the scores it names, kept under packs/<id>/ with a pack.json.

const maxPackBytes = 64 << 20

func (s *Store) packsDir() string { return filepath.Join(s.dir, "packs") }

// ImportPack unpacks a course pack and returns its book.
func (s *Store) ImportPack(fileName string, data []byte) (course.Book, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return course.Book{}, errors.New("not a zip file")
	}
	files := map[string][]byte{}
	total := 0
	for _, f := range zr.File {
		clean, err := cleanZipPath(f.Name)
		if err != nil {
			return course.Book{}, err
		}
		if f.FileInfo().IsDir() || clean == "" || strings.HasPrefix(clean, "__MACOSX/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return course.Book{}, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxPackBytes+1))
		rc.Close()
		if err != nil {
			return course.Book{}, err
		}
		total += len(b)
		if total > maxPackBytes {
			return course.Book{}, errors.New("course pack too large")
		}
		files[clean] = b
	}
	files = dropTopFolder(files)
	index, ok := files["index.json"]
	if !ok {
		return course.Book{}, errors.New("course pack is missing index.json")
	}
	base := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(filepath.Base(fileName), ".zip"), ".ZIP"))
	var meta struct{ ID, Zh, Title, Unit string }
	if strings.HasPrefix(strings.TrimSpace(string(index)), "{") {
		_ = json.Unmarshal(index, &meta)
	}
	id := sanitizeID(firstNonEmpty(meta.ID, base))
	if _, builtin := course.BookByID(id); builtin {
		id = "pack-" + id
	}
	if id == "" {
		sum := sha256.Sum256(index)
		id = "pack-" + hex.EncodeToString(sum[:4])
	}
	if len(course.Parse(id, index)) == 0 {
		return course.Book{}, errors.New("course pack index.json has no valid entries")
	}
	zh := firstNonEmpty(meta.Zh, meta.Title, base, id)
	b := course.Book{ID: id, Zh: zh, Title: firstNonEmpty(meta.Title, zh), Unit: firstNonEmpty(meta.Unit, "首曲子")}
	staging, err := os.MkdirTemp(s.dir, ".pack-")
	if err != nil {
		return course.Book{}, err
	}
	defer os.RemoveAll(staging)
	for rel, data := range files {
		out := filepath.Join(staging, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return course.Book{}, err
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return course.Book{}, err
		}
	}
	mb, _ := json.Marshal(map[string]string{"id": b.ID, "zh": b.Zh, "title": b.Title, "unit": b.Unit})
	if err := os.WriteFile(filepath.Join(staging, "pack.json"), mb, 0o644); err != nil {
		return course.Book{}, err
	}
	if err := os.MkdirAll(s.packsDir(), 0o755); err != nil {
		return course.Book{}, err
	}
	target := filepath.Join(s.packsDir(), id)
	_ = os.RemoveAll(target)
	if err := os.Rename(staging, target); err != nil {
		return course.Book{}, err
	}
	return b, nil
}

// Packs are the imported books, by id.
func (s *Store) Packs() []course.Book {
	names, _ := os.ReadDir(s.packsDir())
	var out []course.Book
	for _, n := range names {
		if strings.HasPrefix(n.Name(), ".") || !n.IsDir() {
			continue
		}
		var m struct{ ID, Zh, Title, Unit string }
		b, err := os.ReadFile(filepath.Join(s.packsDir(), n.Name(), "pack.json"))
		if err != nil || json.Unmarshal(b, &m) != nil {
			continue
		}
		id := firstNonEmpty(m.ID, n.Name())
		zh := firstNonEmpty(m.Zh, id)
		out = append(out, course.Book{ID: id, Zh: zh, Title: firstNonEmpty(m.Title, zh), Unit: firstNonEmpty(m.Unit, "首曲子")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) packDir(id string) (string, bool) {
	if strings.TrimSpace(id) == "" || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return "", false
	}
	return filepath.Join(s.packsDir(), id), true
}

// PackIndex is an imported book's index.json.
func (s *Store) PackIndex(id string) []byte {
	d, ok := s.packDir(id)
	if !ok {
		return nil
	}
	b, _ := os.ReadFile(filepath.Join(d, "index.json"))
	return b
}

// PackScore reads a score of an imported book, at file or scores/file.
func (s *Store) PackScore(id, file string) ([]byte, bool) {
	d, ok := s.packDir(id)
	if !ok {
		return nil, false
	}
	for _, rel := range []string{file, "scores/" + file} {
		clean, err := cleanZipPath(rel)
		if err != nil || clean == "" {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(d, filepath.FromSlash(clean))); err == nil {
			return b, true
		}
	}
	return nil, false
}

// DeletePack removes an imported book.
func (s *Store) DeletePack(id string) {
	if _, builtin := course.BookByID(id); builtin {
		return
	}
	if d, ok := s.packDir(id); ok {
		_ = os.RemoveAll(d)
	}
}

// cleanZipPath rejects absolute, backslashed and parent paths (zip slip).
func cleanZipPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" || strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, "\\\x00") {
		return "", errors.New("invalid zip entry path: " + raw)
	}
	var parts []string
	for _, p := range strings.Split(raw, "/") {
		if p == ".." || strings.Contains(p, ":") {
			return "", errors.New("zip-slip path rejected: " + raw)
		}
		if p != "" && p != "." {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "/"), nil
}

// dropTopFolder unwraps a zip whose files all sit in one folder.
func dropTopFolder(files map[string][]byte) map[string][]byte {
	if _, ok := files["index.json"]; ok || len(files) == 0 {
		return files
	}
	prefix := ""
	for name := range files {
		top, _, found := strings.Cut(name, "/")
		if !found || (prefix != "" && top != prefix) {
			return files
		}
		prefix = top
	}
	if _, ok := files[prefix+"/index.json"]; !ok {
		return files
	}
	out := map[string][]byte{}
	for name, b := range files {
		out[strings.TrimPrefix(name, prefix+"/")] = b
	}
	return out
}

func sanitizeID(raw string) string {
	var b strings.Builder
	run := false
	for _, r := range strings.ToLower(raw) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			b.WriteRune(r)
			run = false
		} else if !run {
			b.WriteByte('-')
			run = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
