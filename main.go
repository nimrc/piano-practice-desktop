// Piano practice: a native macOS port of the piano-practice iOS app.
package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/content"
	"github.com/nimrc/piano-practice-desktop/internal/app"
	"github.com/nimrc/piano-practice-desktop/internal/engrave"
	"github.com/nimrc/piano-practice-desktop/internal/store"
)

func main() {
	font, err := content.FS.ReadFile("fonts/Bravura.otf")
	if err != nil {
		log.Fatal(err)
	}
	if err := ui.RegisterFont(font, engrave.Family); err != nil {
		log.Fatal(err)
	}
	a := app.New(store.New(store.Dir()))
	// Files opened with the app (Finder, the Dock) import and open.
	mygo.App.OnOpenFile(a.ImportFile)
	mygo.App.WhenReady(func() {
		mygo.App.SetMenu(a.Menu())
		mygo.NewWindow(mygo.WindowOptions{
			Title:         "钢琴练习",
			Width:         1320,
			Height:        880,
			MinWidth:      980,
			MinHeight:     640,
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHiddenInset,
			Content:       ui.View(a.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
