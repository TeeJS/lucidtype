//go:build linux

package main

import (
	"log"
	"time"
)

// showTrayNotice shows a desktop notification (KDE shows it in a corner).
// It closes by itself: after 8 seconds, or 15 for an error, which usually
// says what to do next.
func showTrayNotice(title, text string, isError bool) {
	show := 8 * time.Second
	if isError {
		show = 15 * time.Second
		log.Printf("notice (error): %s: %s", title, text)
	} else {
		log.Printf("notice: %s: %s", title, text)
	}
	linuxNotify(title, text, show)
}
