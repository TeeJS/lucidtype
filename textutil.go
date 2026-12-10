// textutil.go: line-ending helpers shared by the UI and the paste path.
package main

import "strings"

// toLF normalizes line endings to a bare "\n" — what Fyne's text widgets
// expect. Text copied from a Windows app arrives with "\r\n"; a stray "\r"
// would otherwise show up as an odd glyph or a double break on screen.
func toLF(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// toCRLF normalizes line endings to "\r\n", the Windows clipboard convention.
// Collapse any existing "\r\n" to "\n" first so we never double to "\r\r\n".
func toCRLF(s string) string {
	return strings.ReplaceAll(toLF(s), "\n", "\r\n")
}
