//go:build darwin

// notify_darwin.go: showTrayNotice on macOS.
//
// Fyne's own notification is the right tool here (unlike on Windows, where
// it launches PowerShell; see notify_windows.go). In the bundled LucidType.app
// Fyne uses Apple's UNUserNotificationCenter directly: a normal Notification
// Center banner, shown under LucidType's name and icon. macOS asks the user
// once whether LucidType may show notifications. (An unbundled dev build
// falls back to osascript, which is fine for testing.)
package main

import (
	"log"

	"fyne.io/fyne/v2"
)

// showTrayNotice shows a short notification. isError only changes the log
// line: macOS banners have no warning/error styles.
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
