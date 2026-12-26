package tui

// settingsScroll is how the body of a settings screen, the config or the
// project screen, scrolls: what it drew last, and who moved it last.
type settingsScroll struct {
	lines     map[int]int  // the row drawn on each body line, for a click and a page key
	headings  map[int]bool // the body lines a section's heading is drawn on
	placeForm bool         // a form was opened, and has not been drawn since
	reading   bool         // the wheel, or a key that moves on from the first or the last row, scrolled the body: it stays where the user put it until the next key or click
	wheel     bool         // it was the wheel
	away      int          // where the wheel left the cursor's row, as drawn last: -1 above the lines in view, 1 below them, 0 in view
	clicked   bool         // a click chose the row: the body stays while the row is in view, so the row is under the second click too
}

// wheeled, chosen and moved are the wheel, a click on a row and a key.
func (s *settingsScroll) wheeled() { s.reading, s.wheel, s.clicked = true, true, false }
func (s *settingsScroll) chosen()  { s.reading, s.wheel, s.clicked = false, false, true }
func (s *settingsScroll) moved()   { s.reading, s.wheel, s.clicked = false, false, false }

// readsOn is a key that moves on from the first row, up, or from the last, down
// (dir), into the text past it. Where the wheel left that row on the side the
// key moves to, the key brings it back instead, as every key does, and readsOn
// is false.
func (s *settingsScroll) readsOn(dir int) bool {
	s.reading = s.away != dir
	return s.reading
}

// offset is the first line in view of text, the screen as drawn, that keeps
// the lines top to at in view (inViewOverMore). A heading left alone on the last
// line of the text, its rows under the mark that says more is below, reads as
// an empty section, so the body scrolls on a line to show its first row when
// that keeps top in view.
func (s *settingsScroll) offset(sf surface, text string, top, at int) int {
	last := lastOffset(text, sf.room)
	end := sf.offset + sf.room // the line after the last one shown
	if sf.offset < last {
		end-- // the mark stands on it
	}
	inView := at >= sf.offset && at < end
	switch s.away = 0; {
	case s.wheel && at < sf.offset:
		s.away = -1
	case s.wheel && at >= end:
		s.away = 1
	}
	if s.reading || s.clicked && inView {
		return sf.offset
	}
	// The heading goes where the body has no room for it over the row, the
	// lines under the row and the mark that says more is below.
	if s.headings[top] && at-top+1 > sf.room-1 {
		top++
	}
	offset := inViewOverMore(text, sf.offset, top, at, sf.room)
	if s.headings[offset+sf.room-2] && top > offset && offset < last {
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
