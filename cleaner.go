// cleaner.go: the Cleaner interface — LucidType's pluggable text-cleanup seam.
//
// Cleanup mode takes the text the user has selected, sends it to a "cleaner,"
// and pastes the result back over the selection. A Cleaner is anything that
// can turn input text into cleaned-up text. v1's implementation talks to a
// local LLM via litellm (see cleaner_llm.go); other engines (e.g. a local
// LanguageTool server) can implement this same interface later without the
// rest of the app changing. That's the whole point of defining an interface
// here rather than calling the LLM directly from the orchestrator.
package main

import "context"

// Cleaner turns input text into cleaned-up text.
//
// The context lets the caller bound how long a single cleanup may take and
// cancel it: cleanup is triggered by a keypress, and we never want a slow or
// hung server to wedge the app, so the orchestrator will pass a context with
// a timeout.
//
// Implementations MUST honor this failure contract — the rest of the app
// relies on it to protect the user's text (a charter non-negotiable: a failed
// cleanup must never corrupt or lose the original selection):
//   - On success, return the cleaned text and a nil error.
//   - On ANY failure (network, bad HTTP status, timeout, unparseable reply),
//     return a non-nil error. The orchestrator pastes nothing on error and
//     leaves the highlighted selection untouched.
//   - NEVER return an empty string with a nil error. The orchestrator treats a
//     successful-but-empty result as a failure and refuses to paste it (an
//     empty paste would wipe the selection). An implementation that simply has
//     no improvements to make should return the original text unchanged, not "".
type Cleaner interface {
	Clean(ctx context.Context, text string) (string, error)
}
