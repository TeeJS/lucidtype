// apps.go: extra AI instructions for particular apps ("casual in Teams").
//
// An app is recognised by its window title, which names the program for most
// of them ("Inbox - Outlook", "Chat | Microsoft Teams") and the site in a
// browser ("Gmail - Google Chrome"). Reading the title is all it takes; the
// title is never stored or logged.
package main

import (
	_ "embed"
	"strings"
)

// AppRule is one app and what to tell the AI about text going into it.
type AppRule struct {
	App          string `json:"app"` // part of the window title, any case
	Instructions string `json:"instructions"`
}

// defaultAppPrompt introduces a rule's instructions. A prompt, so it is data
// and can be overridden in config.json (app_prompt).
//
//go:embed app_prompt.txt
var defaultAppPrompt string

// ruleFor returns the first rule whose app is part of title.
func ruleFor(title string, rules []AppRule) (AppRule, bool) {
	title = strings.ToLower(title)
	for _, r := range rules {
		app := strings.ToLower(strings.TrimSpace(r.App))
		if app != "" && strings.TrimSpace(r.Instructions) != "" && strings.Contains(title, app) {
			return r, true
		}
	}
	return AppRule{}, false
}

// promptForApp appends the matching rule's instructions to an AI instruction.
func promptForApp(prompt, appPrompt, title string, rules []AppRule) string {
	r, ok := ruleFor(title, rules)
	if !ok {
		return prompt
	}
	if strings.TrimSpace(appPrompt) == "" {
		appPrompt = defaultAppPrompt
	}
	return strings.TrimRight(prompt, "\n") + "\n\n" + strings.TrimSpace(appPrompt) + "\n" + strings.TrimSpace(r.Instructions)
}
