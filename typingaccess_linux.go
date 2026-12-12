//go:build linux

package main

// typingaccess_linux.go: whether LucidType may type into other apps, and the
// "Fix typing access" repair (Settings > General).
//
// LucidType pastes by pressing keys on a virtual keyboard (/dev/uinput). The
// .deb's udev rule gives the logged-in user that device. If the rule was
// never applied (the driver wasn't loaded, the device node is older than the
// rule), the keyboard can't be created and nothing is pasted. The repair
// runs the package's own root helper through pkexec, which asks for an
// administrator password in the desktop's usual dialog. It is offered only
// where the package installed the helper; a copy run from a build folder
// has none and says so.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"time"
)

const (
	grantHelperPath = "/usr/libexec/lucidtype/grant-uinput"
	pkexecPath      = "/usr/bin/pkexec"
)

func typingAccessSupported() bool { return true }

// typingReady reports whether the virtual keyboard exists (or can be made).
func typingReady() bool {
	_, err := keyboard()
	return err == nil
}

// recheckTyping forgets a remembered failure and tries again, without
// privileges. It changes no permissions.
func recheckTyping() bool {
	kbMu.Lock()
	kbErr = nil
	kbMu.Unlock()
	return typingReady()
}

// typingFixAvailable reports whether this install has the repair.
func typingFixAvailable() bool {
	return isFile(grantHelperPath) && isFile(pkexecPath)
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// errFixCancelled: the password dialog was closed or the password refused.
var errFixCancelled = errors.New("The password dialog was closed, so nothing was changed.")

// fixTypingAccess runs the repair and reports whether typing works after it.
// It blocks until the password dialog is answered; call it off the UI thread.
// Its errors are whole sentences, shown to the user as they are.
func fixTypingAccess() error {
	if typingReady() {
		return nil
	}
	if !typingFixAvailable() {
		return errors.New("This copy of LucidType wasn't installed from the .deb package, so it has no repair.")
	}
	err := exec.Command(pkexecPath, "--disable-internal-agent", grantHelperPath).Run()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			log.Printf("typing access: helper exit code %d", exit.ExitCode())
			switch exit.ExitCode() {
			case 126, 127: // pkexec: dismissed, or not authorised
				return errFixCancelled
			case 13:
				return errors.New("Linux refused to apply the access rule. Restarting the computer usually sets it right.")
			default:
				return fmt.Errorf("The repair stopped with code %d.", exit.ExitCode())
			}
		}
		return fmt.Errorf("The repair couldn't be started: %w.", err)
	}
	// The permission arrives a moment after the helper returns.
	for i := 0; i < 10; i++ {
		if recheckTyping() {
			log.Print("typing access: fixed")
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("The repair ran, but LucidType still can't type. Log out and back in, then try again.")
}

// tellTypingBlocked tells the user that typing is blocked and opens Settings
// on the tab with the Fix typing access button. It reports false when typing
// isn't the problem, so the caller shows its ordinary paste notice.
func tellTypingBlocked(onClipboard bool) bool {
	if _, err := keyboard(); !errors.Is(err, errNoTyping) {
		return false
	}
	text := "Linux hasn't given LucidType access to its virtual keyboard. "
	if onClipboard {
		text += "Your text is on the clipboard: press Ctrl+V to paste it. "
	}
	text += "Settings opens on the General tab: press Fix typing access there."
	tellFailure(failureTyping, "LucidType can't type into other apps", text, "General")
	return true
}
