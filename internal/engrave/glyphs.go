// Package engrave lays a score out as music is printed: systems of
// measures with staves, clefs, notes, beams, ties, slurs, fingering and
// marks, drawn with the Bravura font (SMuFL). Layout is pure geometry in
// DIPs; Draw paints it.
package engrave

// SMuFL code points.
const (
	gClef          = ''
	fClef          = ''
	cClef          = ''
	gClefChange    = ''
	fClefChange    = ''
	brace          = ''
	noteheadWhole  = ''
	noteheadHalf   = ''
	noteheadBlack  = ''
	flag8thUp      = ''
	flag8thDown    = ''
	restWhole      = ''
	restHalf       = ''
	restQuarter    = ''
	rest8th        = ''
	accFlat        = ''
	accNatural     = ''
	accSharp       = ''
	accDoubleSharp = ''
	accDoubleFlat  = ''
	timeSig0       = ''
	augDot         = ''
	accentAbove    = ''
	accentBelow    = ''
	staccatoAbove  = ''
	staccatoBelow  = ''
	tenutoAbove    = ''
	tenutoBelow    = ''
	fermataAbove   = ''
	fermataBelow   = ''
	repeatDot      = ''
	tuplet0        = ''
	fingering0     = ''
	dynamicP       = ''
	dynamicM       = ''
	dynamicF       = ''
	dynamicR       = ''
	dynamicS       = ''
	dynamicZ       = ''
	dynamicN       = ''
	ottava         = ''
	ottavaBassaVb  = ''
	ottavaAlta     = ''
)

// Widths in staff spaces, from Bravura's metadata.
const (
	wBlack   = 1.18
	wWhole   = 1.688
	wSharp   = 0.996
	wFlat    = 0.904
	wNatural = 0.672
	wGClef   = 2.684
	wFClef   = 2.756
	wDot     = 0.4
	wDigit   = 1.8
)

func dynamicRune(r rune) (rune, bool) {
	switch r {
	case 'p':
		return dynamicP, true
	case 'm':
		return dynamicM, true
	case 'f':
		return dynamicF, true
	case 'r':
		return dynamicR, true
	case 's':
		return dynamicS, true
	case 'z':
		return dynamicZ, true
	case 'n':
		return dynamicN, true
	}
	return 0, false
}
