//go:build darwin

package speech

import (
	"encoding/json"
	"time"
)

// Engine names, as the helper reports them.
const (
	// EngineSpeechAnalyzer is Apple's newer engine (macOS 26+): on-device,
	// no Dictation setting needed, no permission prompt. The good one.
	EngineSpeechAnalyzer = "speechanalyzer"
	// EngineSFSpeech is the older SFSpeechRecognizer: used below macOS 26,
	// or after SpeechAnalyzer failed 3 times in a row. It misses many
	// short dictation lines, and without Dictation on it uses Apple's servers.
	EngineSFSpeech = "sfspeech"
)

// Status is everything the UI needs to show about the speech helper.
type Status struct {
	Running bool // the helper process is alive
	Ready   bool // it said "ready" AND answered a test request on Port

	Host string // where to send Wyoming requests (127.0.0.1)
	Port int    // the STT port actually in use (see Options.PreferredPort)

	Engine     string // EngineSpeechAnalyzer or EngineSFSpeech
	OnDevice   bool   // recognition runs on this Mac (not Apple's servers)
	SpeechAuth string // Speech Recognition permission: authorized / denied / notDetermined / restricted
	Language   string // e.g. "en-US"

	// AppleServers is the one users must be told about plainly: speech is
	// being sent to Apple's servers instead of staying on this Mac (usually
	// because Dictation is off in System Settings). It tracks the CURRENT
	// state: re-derived on every helper start ("ready"), then set from each
	// transcription's actual path ("stt-path"), so turning Dictation back on
	// clears it with the next dictation.
	AppleServers bool

	Warning string // latest non-fatal problem (e.g. "SpeechAnalyzer unavailable; using SFSpeechRecognizer")
	Error   string // latest fatal problem (helper failed to start, port not answering…)

	Restarts int       // consecutive restarts since the last successful ready
	Since    time.Time // when this status last changed
}

// helperLine is one JSON status line from the helper's stdout. Only the
// fields we use; the ready line also lists every TTS voice, which we ignore.
type helperLine struct {
	Event      string `json:"event"`
	Host       string `json:"host"`
	STTPort    int    `json:"sttPort"`
	Engine     string `json:"engine"`
	OnDevice   bool   `json:"onDevice"`
	SpeechAuth string `json:"speechAuth"`
	Language   string `json:"language"`
	Code       string `json:"code"`
	Message    string `json:"message"`
}

// applyLine updates st from one stdout line of the helper. It returns
// whether the line was a "ready" event (the caller then health-checks the
// port before marking Ready). Lines that aren't JSON are ignored (false).
// Pure function, so the protocol handling is unit-tested.
func applyLine(st *Status, line []byte) (ready bool) {
	var l helperLine
	if json.Unmarshal(line, &l) != nil {
		return false
	}
	switch l.Event {
	case "ready":
		if l.Host != "" {
			st.Host = l.Host
		}
		if l.STTPort != 0 {
			st.Port = l.STTPort
		}
		st.Engine = l.Engine
		if st.Engine == "" {
			st.Engine = EngineSFSpeech // older helpers didn't report it
		}
		st.OnDevice = l.OnDevice
		// A fresh helper process: forget the last one's path. SpeechAnalyzer
		// is always on-device; the older engine is on-device only when the
		// language supports it (and Dictation is on: known after a request).
		st.AppleServers = st.Engine == EngineSFSpeech && !l.OnDevice
		st.SpeechAuth = l.SpeechAuth
		st.Language = l.Language
		st.Error = ""
		return true
	case "stt-path":
		// One per transcription: the path it actually took (our helper change).
		if l.Engine != "" {
			st.Engine = l.Engine
		}
		st.OnDevice = l.OnDevice
		st.AppleServers = !l.OnDevice
	case "auth":
		st.SpeechAuth = l.SpeechAuth
	case "stt-error":
		switch l.Code {
		case "dictation-off":
			// "On-device recognition needs Dictation … Using Apple's servers until then."
			st.AppleServers = true
			st.OnDevice = false
		case "analyzer-off":
			// SpeechAnalyzer failed 3 times: the helper switched engines for good.
			st.Engine = EngineSFSpeech
		}
		st.Warning = l.Message
	case "error":
		st.Error = l.Message
	}
	return false
}

// backoff is the wait before restart number n (0-based): 2 s, 4, 8, 16,
// then 32 s capped at 30 s. Same schedule as Bedrock's macSpeech.js.
func backoff(n int) time.Duration {
	if n > 4 {
		n = 4
	}
	d := 2 * time.Second << n
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}
