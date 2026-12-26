package tui

// settingsScroll is how the body of a settings screen, the config or the
// project screen, scrolls: what it drew last, and who moved it last.
type settingsScroll struct {
	lines     map[int]int  // the row drawn on each body line, for a click and a page key
	headings  map[int]bool // the body lines a section's heading is drawn on
	placeForm bool         // a form was opened, and has not been drawn since
	reading   bool         // the pointer or Up on the first row moved last: the body stays where it is until the next key, so a row is under the second click of a double click too
	room      int          // the lines the body had when it was drawn last
}

// offset is the first line in view of text, the screen as drawn, that keeps
// the lines top to at in view, at the least scroll that does it. Lines more
// than the body holds show from top. A heading left alone on the last line,
// its rows under the screen, reads as an empty section, so the body scrolls on
// a line to show its first row when that keeps top in view.
func (s *settingsScroll) offset(sf surface, text string, top, at int) int {
	// A shorter terminal can leave the cursor's row under the last line, which
	// the footer's keys still act on.
	if s.room != sf.room {
		s.reading = false
	}
	s.room = sf.room
	if s.reading {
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
