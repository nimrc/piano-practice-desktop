// Package hands is a native module: the 跟弹 demo's robot hands over a
// keyboard, drawn with RealityKit, their fingering and motion planned by
// mechanical-pianist's planner running in JavaScriptCore (see AGENTS.md and
// scripts/hands).
package hands

import (
	"io"

	"github.com/egoist/mygo/native"
)

// View shows the two hands; it plans once per piece and plays in step with
// the app's demo.
//
//mygo:native
type View interface {
	native.View
	// Load plans a piece: JSON {"secPerWhole": s, "notes": [{"midi", "start",
	// "dur" (whole notes), "hand" ("L"/"R"), "finger"?}]}. OnPlanned reports.
	Load(pieceJSON string)
	// Play moves from whole note fromWhole at msPerWhole, starting delayMs
	// from now.
	Play(fromWhole, msPerWhole, delayMs float64)
	// Stop holds the hands where they are.
	Stop()
	// Seek poses the hands at whole note whole.
	Seek(whole float64)
	// OnPlanned calls f when a plan is ready or failed.
	OnPlanned(f func(ok bool, message string)) io.Closer
}
