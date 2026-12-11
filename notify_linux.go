//go:build linux

package main

import (
	"log"

	"fyne.io/fyne/v2"
)

// showTrayNotice shows a desktop notification (Fyne sends it over D-Bus to
// the desktop's notification service; KDE shows it top-right). isError only
// changes the log line.
func showTrayNotice(title, text string, isError bool) {
	if isError {
		log.Printf("notice (error): %s: %s", title, text)
	} else {
		log.Printf("notice: %s: %s", title, text)
	}
	if fyneApp == nil {
		return
	}
	fyneApp.SendNotification(fyne.NewNotification(title, text))
}
