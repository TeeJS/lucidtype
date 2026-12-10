// version.go: the version shown at the top of the tray menu.
//
// Stamped in at build time, so it can't drift from the release tag:
//
//	go build -ldflags="-H windowsgui -s -w -X main.version=0.2.0" -o lucidtype.exe
//
// A build without the -X flag (a local test build) reads "dev".
package main

var version = "dev"

// versionLabel is the tray menu's first line, e.g. "LucidType 0.2.0".
func versionLabel() string {
	return "LucidType " + version
}
