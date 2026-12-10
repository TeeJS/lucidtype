//go:build darwin

// Command speechtest is a manual check for internal/mac/speech: it starts
// LucidType's Apple-speech helper, prints its status as it changes, and
// optionally sends a WAV file to it over Wyoming and prints the transcript.
//
//	speechtest -helper build/LucidType.app/Contents/MacOS/lucidtype-speech
//	speechtest -helper ... -wav mic.wav          # transcribe a recording
//	speechtest -helper ... -wav mic.wav -keep 30 # then stay up 30 s
//
// The WAV must be 16-bit PCM (any rate, mono or stereo), e.g. from
// internal/mac/cmd/audiotest -record, or from `say -o x.wav --data-format=LEI16@48000`.
package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/TeeJS/lucidtype/internal/mac/speech"
)

func main() {
	helper := flag.String("helper", speech.DefaultHelperPath(), "path to the lucidtype-speech helper")
	lang := flag.String("lang", "en-US", "recognition language")
	port := flag.Int("port", speech.DefaultPort, "preferred STT port (busy → any free port)")
	wav := flag.String("wav", "", "16-bit PCM WAV to transcribe")
	keep := flag.Int("keep", 0, "seconds to keep the helper running afterwards")
	flag.Parse()

	fmt.Printf("macOS 26+ and helper present (option offered): %v\n", speech.Available(*helper))

	s := speech.New(speech.Options{
		HelperPath:    *helper,
		Language:      *lang,
		PreferredPort: *port,
		OnStatus: func(st speech.Status) {
			fmt.Printf("status: running=%v ready=%v port=%d engine=%q onDevice=%v appleServers=%v auth=%q restarts=%d warning=%q error=%q\n",
				st.Running, st.Ready, st.Port, st.Engine, st.OnDevice, st.AppleServers, st.SpeechAuth, st.Restarts, st.Warning, st.Error)
		},
		Log: func(m string) {
			if len(m) > 200 {
				m = m[:200] + "…"
			}
			fmt.Println("log:", m)
		},
	})
	if err := s.Start(); err != nil {
		fmt.Println("start:", err)
		os.Exit(1)
	}
	defer s.Stop()

	deadline := time.Now().Add(15 * time.Second)
	for !s.Status().Ready {
		if time.Now().After(deadline) {
			fmt.Println("helper never became ready")
			os.Exit(1)
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("ready at", s.Addr())

	if *wav != "" {
		pcm, rate, ch, err := readWAV(*wav)
		if err != nil {
			fmt.Println("wav:", err)
			os.Exit(1)
		}
		fmt.Printf("sending %s: %.2f s, %d Hz, %d ch\n", *wav, float64(len(pcm))/float64(rate*2*ch), rate, ch)
		start := time.Now()
		text, err := transcribe(s.Addr(), *lang, pcm, rate, ch)
		if err != nil {
			fmt.Println("transcribe:", err)
			os.Exit(1)
		}
		fmt.Printf("transcript (%.2f s): %q\n", time.Since(start).Seconds(), text)
	}
	if *keep > 0 {
		time.Sleep(time.Duration(*keep) * time.Second)
	}
	fmt.Println("final:", fmt.Sprintf("%+v", s.Status()))
}

// transcribe does the same Wyoming exchange as LucidType's transcriber.go:
// transcribe → audio-start → audio-chunk × N → audio-stop → ← transcript.
func transcribe(addr, lang string, pcm []byte, rate, ch int) (string, error) {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	format := map[string]any{"rate": rate, "width": 2, "channels": ch}
	send := func(typ string, data map[string]any, payload []byte) error {
		h := map[string]any{"type": typ}
		if data != nil {
			h["data"] = data
		}
		if len(payload) > 0 {
			h["payload_length"] = len(payload)
		}
		b, _ := json.Marshal(h)
		if _, err := conn.Write(append(b, '\n')); err != nil {
			return err
		}
		_, err := conn.Write(payload)
		return err
	}
	if err := send("transcribe", map[string]any{"language": lang}, nil); err != nil {
		return "", err
	}
	if err := send("audio-start", format, nil); err != nil {
		return "", err
	}
	const chunk = 16384
	for off := 0; off < len(pcm); off += chunk {
		end := min(off+chunk, len(pcm))
		if err := send("audio-chunk", format, pcm[off:end]); err != nil {
			return "", err
		}
	}
	if err := send("audio-stop", nil, nil); err != nil {
		return "", err
	}

	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return "", fmt.Errorf("no transcript: %w", err)
		}
		var h struct {
			Type          string          `json:"type"`
			Data          json.RawMessage `json:"data"`
			DataLength    int             `json:"data_length"`
			PayloadLength int             `json:"payload_length"`
		}
		if err := json.Unmarshal(line, &h); err != nil {
			return "", err
		}
		data := []byte(h.Data)
		if h.DataLength > 0 {
			data = make([]byte, h.DataLength)
			if _, err := io.ReadFull(r, data); err != nil {
				return "", err
			}
		}
		if h.PayloadLength > 0 {
			if _, err := io.CopyN(io.Discard, r, int64(h.PayloadLength)); err != nil {
				return "", err
			}
		}
		if h.Type == "transcript" {
			var t struct {
				Text string `json:"text"`
			}
			err := json.Unmarshal(data, &t)
			return t.Text, err
		}
	}
}

// readWAV returns the PCM data of a 16-bit PCM WAV plus its rate/channels.
func readWAV(path string) (pcm []byte, rate, channels int, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, 0, err
	}
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, 0, errors.New("not a WAV file")
	}
	for p := 12; p+8 <= len(b); {
		id, size := string(b[p:p+4]), int(binary.LittleEndian.Uint32(b[p+4:p+8]))
		body := b[p+8 : min(p+8+size, len(b))]
		switch id {
		case "fmt ":
			if binary.LittleEndian.Uint16(body[0:2]) != 1 || binary.LittleEndian.Uint16(body[14:16]) != 16 {
				return nil, 0, 0, errors.New("WAV is not 16-bit PCM")
			}
			channels = int(binary.LittleEndian.Uint16(body[2:4]))
			rate = int(binary.LittleEndian.Uint32(body[4:8]))
		case "data":
			pcm = body
		}
		p += 8 + size + size%2
	}
	if pcm == nil || rate == 0 {
		return nil, 0, 0, errors.New("WAV has no fmt/data chunk")
	}
	return pcm, rate, channels, nil
}
