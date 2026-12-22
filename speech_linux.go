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
func localSpeechChosen() bool              { return false }
func localSpeechNotSetUpText() string      { return "" }

// transcribeSpeech: Linux always uses the server.
func transcribeSpeech(cfg Config, pcm []byte) (string, error) {
	return Transcribe(speechEndpoint(cfg), cfg.Language, pcm)
}

// speechEngineUI is the Settings section for choosing a speech engine.
// Linux has only the server, so it adds nothing.
type speechEngineUI struct{}

func newSpeechEngineUI(Config, []formRow, formRow, func()) speechEngineUI { return speechEngineUI{} }
func (speechEngineUI) title() string                                      { return "Speech-to-text server" }
func (speechEngineUI) rows() []formRow                                    { return nil }
func (speechEngineUI) apply(*Config)                                      {}
func (speechEngineUI) validate() error                                    { return nil }
func (speechEngineUI) close()                                             {}
