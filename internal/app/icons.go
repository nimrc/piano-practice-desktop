package app

import (
	"embed"

	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/course"
)

// Icons are Lucide's (icons/LICENSE), but for the metronome, which it lacks.
//
//go:embed icons/*.svg
var iconFS embed.FS

func icon(name string) *ui.SVG {
	b, err := iconFS.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}

var (
	pageIcons = map[Page]*ui.SVG{
		PageLive:      icon("piano"),
		PageSight:     icon("music"),
		PageInterval:  icon("arrow-up-down"),
		PageMetronome: icon("metronome"),
	}
	overviewIcon = icon("layout-grid")
	statusIcons  = map[course.Status]*ui.SVG{
		course.NotStarted: icon("circle"),
		course.Practicing: icon("circle-dot"),
		course.Passed:     icon("circle-check-big"),
	}
	playIcon = icon("play")
	stopIcon = icon("square")
)
