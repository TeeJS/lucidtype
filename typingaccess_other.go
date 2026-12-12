//go:build !linux

package main

// Typing access is a Linux matter (typingaccess_linux.go). Windows and the
// Mac have their own ways, handled elsewhere.

func typingAccessSupported() bool { return false }
func typingReady() bool           { return true }
func recheckTyping() bool         { return true }
func typingFixAvailable() bool    { return false }
func fixTypingAccess() error      { return nil }
func tellTypingBlocked(bool) bool { return false }
