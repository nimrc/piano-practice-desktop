package practice

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/nimrc/piano-practice-desktop/content"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

// Pins both hands of the two carols (tools/gen_scores.py in the Android repo)
// note by note: "midi:quarters", "|" between measures.
func TestChristmasSongs(t *testing.T) {
	var index []struct{ File, Zh string }
	b, err := content.FS.ReadFile("scores/index.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &index); err != nil {
		t.Fatal(err)
	}
	titles := map[string]string{}
	for _, e := range index {
		titles[e.File] = e.Zh
	}
	for _, c := range []struct {
		file, title string
		time        score.TimeSignature
		right, left string
	}{
		{
			"jingle-bells.musicxml", "铃儿响叮当", score.TimeSignature{Beats: 4, BeatType: 4},
			"64:1 64:1 64:2 | 64:1 64:1 64:2 | 64:1 67:1 60:1.5 62:0.5 | 64:4 | " +
				"65:1 65:1 65:1.5 65:0.5 | 65:1 64:1 64:1 64:0.5 64:0.5 | 64:1 62:1 62:1 64:1 | 62:2 67:2 | " +
				"64:1 64:1 64:2 | 64:1 64:1 64:2 | 64:1 67:1 60:1.5 62:0.5 | 64:4 | " +
				"65:1 65:1 65:1.5 65:0.5 | 65:1 64:1 64:1 64:0.5 64:0.5 | 67:1 67:1 65:1 62:1 | 60:4",
			"48:2 55:2 | 48:2 55:2 | 48:2 55:2 | 48:4 | 53:4 | 48:4 | 50:4 | 55:4 | " +
				"48:2 55:2 | 48:2 55:2 | 48:2 55:2 | 48:4 | 53:4 | 48:4 | 55:4 | 48:4 55:4",
		},
		{
			"we-wish-you-a-merry-christmas.musicxml", "祝你圣诞快乐", score.TimeSignature{Beats: 3, BeatType: 4},
			"62:1 | 67:1 67:0.5 69:0.5 67:0.5 66:0.5 | 64:1 64:1 64:1 | 69:1 69:0.5 71:0.5 69:0.5 67:0.5 | 66:1 62:1 62:1 | " +
				"71:1 71:0.5 72:0.5 71:0.5 69:0.5 | 67:1 64:1 62:0.5 62:0.5 | 64:1 69:1 66:1 | 67:2 62:1 | " +
				"67:1 67:1 67:1 | 66:2 66:1 | 67:1 66:1 64:1 | 62:2 69:1 | " +
				"71:1 69:1 67:1 | 74:1 62:1 62:0.5 62:0.5 | 64:1 69:1 66:1 | 67:2",
			" | 43:3 | 48:3 | 45:3 | 50:3 | 47:3 | 52:3 | 48:2 50:1 | 43:3 | " +
				"43:3 | 50:3 | 45:3 | 50:3 | 43:3 | 47:3 | 48:2 50:1 | 43:2 50:2",
		},
		{
			"santa-claus-is-comin-to-town.musicxml", "圣诞老人进城", score.TimeSignature{Beats: 4, BeatType: 4},
			"67:1 | 64:0.5 65:0.5 67:1 67:1.5 67:0.5 | 69:0.5 71:0.5 72:1 72:2 | 64:0.5 65:0.5 67:1 67:1 67:1 | " +
				"69:0.5 67:0.5 65:1 65:2 | 64:1 67:1 60:1 64:1 | 62:1 65:2 59:1 | 60:7 | 60:3 67:0.5 | " +
				"64:0.5 65:0.5 67:1 67:1.5 67:0.5 | 69:0.5 71:0.5 72:1 72:2 | 64:0.5 65:0.5 67:1 67:1 67:1 | " +
				"69:0.5 67:0.5 65:1 65:2 | 64:1 67:1 60:1 64:1 | 62:1 65:2 59:1 | 60:7 | 60:3",
			" | 48:4 | 53:4 | 48:4 | 53:4 | 48:2 45:2 | 50:2 43:2 | 48:4 | 48:3 | " +
				"48:4 | 53:4 | 48:4 | 53:4 | 48:2 45:2 | 50:2 43:2 | 48:4 | 48:3 55:3",
		},
		{
			"rudolph-the-red-nosed-reindeer.musicxml", "红鼻子驯鹿鲁道夫", score.TimeSignature{Beats: 4, BeatType: 4},
			"67:0.5 69:1 67:0.5 64:1 72:1 | 69:1 67:3 | 67:0.5 69:0.5 67:0.5 69:0.5 67:1 72:1 | 71:4 | " +
				"65:0.5 67:1 65:0.5 62:1 71:1 | 69:1 67:3 | 67:0.5 69:0.5 67:0.5 69:0.5 67:1 69:1 | 64:4 | " +
				"69:1 69:1 72:1 69:1 | 67:1 64:0.5 67:2.5 67:2 | 65:1 69:1 67:1 65:1 | 64:4 | " +
				"62:1 64:1 67:1 69:1 | 71:1 71:1 71:2 | 72:1 72:1 71:1 69:1 | 67:1 65:0.5 62:2.5 62:2 | " +
				"67:0.5 69:1 67:0.5 64:1 72:1 | 69:1 67:3 | 67:0.5 69:0.5 67:0.5 69:0.5 67:1 72:1 | 71:4 | " +
				"65:0.5 67:1 65:0.5 62:1 71:1 | 69:1 67:3 | 67:0.5 69:0.5 67:0.5 69:0.5 67:1 74:1 | 72:4",
			"48:2 55:2 | 48:4 | 43:2 50:2 | 43:4 | 43:2 50:2 | 43:4 | 48:2 55:2 | 48:4 | " +
				"53:4 | 48:4 | 50:2 43:2 | 48:4 | 43:2 50:2 | 43:4 | 50:4 | 43:4 | " +
				"48:2 55:2 | 48:4 | 43:2 50:2 | 43:4 | 43:2 50:2 | 43:4 | 43:2 50:2 | 48:4 55:4",
		},
	} {
		if titles[c.file] != c.title {
			t.Errorf("%s is called %q in the index", c.file, titles[c.file])
		}
		b, err := content.FS.ReadFile("scores/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		l, err := score.Load(string(b))
		if err != nil {
			t.Fatal(err)
		}
		if l.Score.Signatures[0] != c.time {
			t.Errorf("%s: time %v", c.file, l.Score.Signatures[0])
		}
		for hand, want := range map[score.Hand]string{score.Right: c.right, score.Left: c.left} {
			measures := strings.Split(want, "|")
			if l.Measures != len(measures) {
				t.Fatalf("%s: %d measures, want %d", c.file, l.Measures, len(measures))
			}
			got := make([][]string, len(measures))
			for _, s := range l.Score.Steps {
				for _, n := range s.Notes {
					if n.Hand == hand {
						got[s.Measure] = append(got[s.Measure], fmt.Sprintf("%d:%g", n.Midi, n.Duration*4))
					}
				}
			}
			for m, w := range measures {
				if g := strings.Join(got[m], " "); g != strings.TrimSpace(w) {
					t.Errorf("%s: hand %v measure index %d is %q, want %q", c.file, hand, m, g, strings.TrimSpace(w))
				}
			}
		}
	}
}
