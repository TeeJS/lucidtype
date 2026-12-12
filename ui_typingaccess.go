package main

// ui_typingaccess.go: the "Typing into other apps" group in Settings >
// General (Linux only; nil elsewhere). It shows whether LucidType can type,
// and offers the Fix typing access button when it can't.

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// downloadPageURL is where the .deb is.
const downloadPageURL = "https://github.com/TeeJS/lucidtype/releases/latest"

// newTypingAccessGroup returns nil where typing access isn't a thing.
func newTypingAccessGroup() fyne.CanvasObject {
	if !typingAccessSupported() {
		return nil
	}
	status := hint("")
	fixBtn := widget.NewButton("Fix typing access", nil)
	fixBtn.Importance = widget.HighImportance
	checkBtn := widget.NewButton("Check again", nil)
	downloadBtn := widget.NewButton("Open the download page", func() { openURL(downloadPageURL) })

	render := func(note string) {
		switch {
		case typingReady():
			status.SetText(wrapText("Working: LucidType can type and paste into other apps.", hintWidth))
			fixBtn.Hide()
			checkBtn.Hide()
			downloadBtn.Hide()
		case typingFixAvailable():
			text := "Blocked: Linux hasn't given LucidType access to its virtual keyboard, so nothing is pasted. " +
				"Press Fix typing access and enter your password when Linux asks."
			if note != "" {
				text = note
			}
			status.SetText(wrapText(text, hintWidth))
			fixBtn.Show()
			checkBtn.Show()
			downloadBtn.Hide()
		default:
			status.SetText(wrapText("Blocked: Linux hasn't given LucidType access to its virtual keyboard, so nothing is pasted. "+
				"This copy of LucidType wasn't installed from the .deb package, which is what sets that up. Open the download page, install the .deb, and start LucidType again.", hintWidth))
			fixBtn.Hide()
			checkBtn.Show()
			downloadBtn.Show()
		}
	}
	fixBtn.OnTapped = func() {
		fixBtn.Disable()
		checkBtn.Disable()
		status.SetText(wrapText("Waiting for your password…", hintWidth))
		go func() {
			err := fixTypingAccess()
			fyne.Do(func() {
				fixBtn.Enable()
				checkBtn.Enable()
				if err != nil {
					render("Not fixed. " + err.Error())
					return
				}
				render("")
			})
		}()
	}
	checkBtn.OnTapped = func() {
		recheckTyping()
		render("")
	}
	render("")
	return group("Typing into other apps", status, container.NewHBox(fixBtn, checkBtn, downloadBtn))
}
