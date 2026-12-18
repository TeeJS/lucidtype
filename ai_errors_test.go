package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Only errors that a setting fixes get a Settings tab; the message is kept.
func TestLinkAIErrorToSettings(t *testing.T) {
	if linkAIErrorToSettings(nil, true, "Cleanup") != nil {
		t.Error("no error must stay no error")
	}

	timeout := linkAIErrorToSettings(errors.New("Claude timed out"), true, "Rewrite")
	if tab, button, ok := settingsLink(timeout); !ok || tab != "Rewrite" || button != "Change the request timeout" {
		t.Errorf("timeout: got %q %q %v", tab, button, ok)
	}
	if timeout.Error() != "Claude timed out" {
		t.Errorf("the message must be unchanged, got %q", timeout.Error())
	}

	missing := linkAIErrorToSettings(fmt.Errorf("request: %w", cliMissing("Codex isn't installed")), false, "Cleanup")
	if tab, button, ok := settingsLink(missing); !ok || tab != "Cleanup" || button != "Show how to install it" {
		t.Errorf("missing program: got %q %q %v", tab, button, ok)
	}

	// The AI answering with an error is not fixed in Settings.
	other := linkAIErrorToSettings(errors.New("Claude failed: You've hit your limit"), false, "Cleanup")
	if _, _, ok := settingsLink(other); ok {
		t.Error("an ordinary AI error must not get a Settings button")
	}
}

// No message may still send the user looking for a setting by name.
func TestAIErrorTextsNameNoSettingsPath(t *testing.T) {
	_, err := findCLI("lucidtype-no-such-program-xyz")
	if err == nil {
		t.Skip("a program by that name exists here")
	}
	if !errors.Is(err, errCLIMissing) {
		t.Errorf("findCLI's error must be marked as a missing program: %v", err)
	}
	if strings.Contains(err.Error(), "Settings") {
		t.Errorf("findCLI's message names a setting: %q", err)
	}
}

func TestTimedOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	<-ctx.Done()
	if !timedOut(ctx) {
		t.Error("a context whose deadline passed must count as timed out")
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if timedOut(ctx2) {
		t.Error("a cancelled context is not a timeout")
	}
}

// Cleanup with no AI set up: the error names Cleanup and links to it.
func TestTransformTextNotSetUpLinksToTab(t *testing.T) {
	old := appConfig.Load()
	cfg := Config{}
	appConfig.Store(&cfg)
	t.Cleanup(func() { appConfig.Store(old) })

	_, err := transformText("cleanup", "some text")
	if tab, button, ok := settingsLink(err); !ok || tab != "Cleanup" || button != "Set up Cleanup" {
		t.Fatalf("got %v (%q %q %v)", err, tab, button, ok)
	}
	_, err = transformText("professional", "some text")
	if tab, _, ok := settingsLink(err); !ok || tab != "Rewrite" {
		t.Fatalf("a style must link to Rewrite, got %v", err)
	}
}

// The review window shows the button next to the error, and it opens the tab.
func TestReviewWindowErrorButtonOpensSettings(t *testing.T) {
	oldApp, oldOpen, oldCfg := fyneApp, failureOpenTabFn, appConfig.Load()
	fyneApp = test.NewApp()
	fyneApp.Settings().SetTheme(lucidTheme{theme.DefaultTheme()})
	cfg := Config{}
	appConfig.Store(&cfg)
	var opened []string
	failureOpenTabFn = func(tab string) { opened = append(opened, tab) }
	t.Cleanup(func() {
		fyneApp, failureOpenTabFn = oldApp, oldOpen
		appConfig.Store(oldCfg)
		setTransformNoticeSink(nil)
	})

	ran := make(chan struct{}, 1)
	transform := func(option, text string) (string, error) {
		defer func() { ran <- struct{}{} }()
		return "", linkAIErrorToSettings(errors.New("Claude timed out"), true, "Cleanup")
	}
	buildReviewWindow("um so the meeting is on thursday", "cleanup", transform, *new(sourceApp), func(bool, string) {})
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the transform never ran")
	}
	wins := fyneApp.Driver().AllWindows()
	w := wins[len(wins)-1]

	var btn *widget.Button
	for i := 0; i < 100 && btn == nil; i++ {
		time.Sleep(20 * time.Millisecond)
		if b := findButton(w.Content(), "Change the request timeout"); b != nil && b.Visible() {
			btn = b
		}
	}
	if btn == nil {
		t.Fatal("the review window must show a \"Change the request timeout\" button next to the error")
	}
	saveShot(t, w, "review-timeout-button.png")
	test.Tap(btn)
	if len(opened) != 1 || opened[0] != "Cleanup" {
		t.Fatalf("the button must open Settings on the Cleanup tab, got %q", opened)
	}
	w.Close()
}
