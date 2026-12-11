//go:build linux

package main

// speech_linux.go: on Linux, speech always goes to the Whisper server, as
// on Windows (speech_darwin.go has the Mac's built-in engine).

func platformFirstRunDefaults(*Config)     {}
func startSpeechEngine(Config)             {}
func stopSpeechEngine()                    {}
func speechEngineChanged(old, next Config) {}
func speechConfigured(cfg Config) bool     { return cfg.EndpointConfigured() }
func speechEndpoint(cfg Config) string     { return cfg.Endpoint() }

// speechEngineUI is the Settings section for choosing a speech engine.
// Linux has only the server, so it adds nothing.
type speechEngineUI struct{}

func newSpeechEngineUI(Config, []formRow, func()) speechEngineUI { return speechEngineUI{} }
func (speechEngineUI) title() string                             { return "Speech-to-text server" }
func (speechEngineUI) rows() []formRow                           { return nil }
func (speechEngineUI) apply(*Config)                             {}
func (speechEngineUI) close()                                    {}
