package store

import (
	"archive/zip"
	"bytes"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	w.Close()
	return buf.Bytes()
}

func TestImportPack(t *testing.T) {
	s := New(t.TempDir())
	index := `{"zh":"我的教程","unit":"首","entries":[{"id":"a","label":"第一首","file":"a.musicxml","key":"C","time":"4/4","bpm":72}]}`
	b, err := s.ImportPack("My Book.zip", zipOf(t, map[string]string{"book/index.json": index, "book/scores/a.musicxml": "<score/>"}))
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != "my-book" || b.Zh != "我的教程" || b.Unit != "首" {
		t.Fatalf("book %+v", b)
	}
	if got := s.Packs(); len(got) != 1 || got[0].ID != "my-book" {
		t.Fatalf("packs %+v", got)
	}
	if data, ok := s.PackScore("my-book", "a.musicxml"); !ok || string(data) != "<score/>" {
		t.Fatalf("score %q %v", data, ok)
	}
	s.DeletePack("my-book")
	if len(s.Packs()) != 0 {
		t.Fatal("not deleted")
	}
}

func TestImportPackRejects(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.ImportPack("x.zip", []byte("nope")); err == nil {
		t.Fatal("accepted a non-zip")
	}
	if _, err := s.ImportPack("x.zip", zipOf(t, map[string]string{"a.musicxml": ""})); err == nil {
		t.Fatal("accepted a pack without index.json")
	}
	if _, err := s.ImportPack("x.zip", zipOf(t, map[string]string{"../evil": "", "index.json": "[]"})); err == nil {
		t.Fatal("accepted zip slip")
	}
	if b, err := s.ImportPack("beyer.zip", zipOf(t, map[string]string{"index.json": `[{"id":"a","label":"a","file":"a.xml","key":"C","time":"4/4","bpm":60}]`})); err != nil || b.ID != "pack-beyer" {
		t.Fatalf("built-in id clash: %+v %v", b, err)
	}
}
