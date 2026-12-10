package main

import "testing"

// edgeWhitespace feeds the "re-attach the selection's spacing" step of
// runReviewFlow: whatever it returns is glued back around the cleaned text
// before pasting, so getting an edge wrong either eats a newline (the bug this
// fixes) or doubles one.
func TestEdgeWhitespace(t *testing.T) {
	cases := []struct {
		name              string
		in                string
		leading, trailing string
	}{
		{"no edge whitespace", "hello world.", "", ""},
		{"trailing CRLF (clipboard line ending)", "hello world.\r\n", "", "\r\n"},
		{"trailing blank line", "hello world.\r\n\r\n", "", "\r\n\r\n"},
		{"trailing bare LF", "hello world.\n", "", "\n"},
		{"leading newline", "\nhello", "\n", ""},
		{"both edges, mixed", "\r\n\thello\nworld \r\n\r\n", "\r\n\t", " \r\n\r\n"},
		{"interior newlines untouched", "a\r\n\r\nb", "", ""},
		{"empty", "", "", ""},
		// Can't reach the paste step (runReviewFlow aborts on all-whitespace
		// originals), but the helper must still not double-count it.
		{"all whitespace counts once", " \r\n ", " \r\n ", ""},
	}
	for _, c := range cases {
		lead, trail := edgeWhitespace(c.in)
		if lead != c.leading || trail != c.trailing {
			t.Errorf("%s: edgeWhitespace(%q) = (%q, %q); want (%q, %q)",
				c.name, c.in, lead, trail, c.leading, c.trailing)
		}
	}
}
