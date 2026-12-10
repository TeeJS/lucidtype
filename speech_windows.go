//go:build windows

// speech_windows.go: on Windows, speech always goes to the Whisper server in
// Settings, so the speech-engine seam (see speech_darwin.go for the Mac's
// Apple speech) is just today's behaviour.
package main

func platformFirstRunDefaults(*Config)     {}
func startSpeechEngine(Config)             {}
func stopSpeechEngine()                    {}
func speechEngineChanged(old, next Config) {}
func speechConfigured(cfg Config) bool     { return cfg.EndpointConfigured() }
func speechEndpoint(cfg Config) string     { return cfg.Endpoint() }

// speechEngineUI is the Settings section for choosing a speech engine.
// Windows has only the Whisper server, so it adds nothing.
type speechEngineUI struct{}

func newSpeechEngineUI(Config, []formRow, func()) speechEngineUI { return speechEngineUI{} }
func (speechEngineUI) title() string                             { return "Speech-to-text server" }
func (speechEngineUI) rows() []formRow                           { return nil }
func (speechEngineUI) apply(*Config)                             {}
func (speechEngineUI) close()                                    {}
