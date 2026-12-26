package tui

// settingsScroll is how the body of a settings screen, the config or the
// project screen, scrolls: what it drew last, and who moved it last.
type settingsScroll struct {
	lines     map[int]int  // the row drawn on each body line, for a click and a page key
	headings  map[int]bool // the body lines a section's heading is drawn on
	placeForm bool         // a form was opened, and has not been drawn since
	reading   bool         // the wheel, or Up on the first row, scrolled the body: it stays where the user put it until the next key or click
	clicked   bool         // a click chose the row: the body stays while the row is in view, so the row is under the second click too
}

// wheeled, chosen and moved are the wheel, a click on a row and a key.
func (s *settingsScroll) wheeled() { s.reading, s.clicked = true, false }
func (s *settingsScroll) chosen()  { s.reading, s.clicked = false, true }
func (s *settingsScroll) moved()   { s.reading, s.clicked = false, false }

// offset is the first line in view of text, the screen as drawn, that keeps
// the lines top to at in view, at the least scroll that does it. Lines more
// than the body holds show from top. A heading left alone on the last line,
// its rows under the screen, reads as an empty section, so the body scrolls on
// a line to show its first row when that keeps top in view.
func (s *settingsScroll) offset(sf surface, text string, top, at int) int {
	if s.reading || s.clicked && at >= sf.offset && at < sf.offset+sf.room {
		return sf.offset
	}
	h, last := sf.room, lastOffset(text, sf.room)
	offset := min(sf.offset, last)
	switch {
	case at-top+1 > h, top < offset:
		offset = top
	case at >= offset+h:
		offset = at + 1 - h
	}
	if s.headings[offset+h-1] && top > offset {
		offset++
	}
	// A heading's blank line on the first line stands under the subtitle's
	// own: two empty lines of a short body. The heading takes its place when
	// that keeps top in view.
	if s.headings[offset+1] && top > offset && offset < last {
		offset++
	}
	return offset
}
