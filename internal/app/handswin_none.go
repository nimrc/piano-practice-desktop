//go:build !hands

package app

import "github.com/egoist/mygo/ui"

// handsBuilt says the robot hands are in this build: not without -tags=hands.
const handsBuilt = false

func (a *App) handsWindow(*scoreModel, ui.Reader[ui.Size]) {}
