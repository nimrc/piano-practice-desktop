// Package content holds what the app ships: the course books and built-in
// scores (MusicXML, as the iOS app has them), the piano samples and the
// music font.
package content

import "embed"

//go:embed scores piano fonts
var FS embed.FS
