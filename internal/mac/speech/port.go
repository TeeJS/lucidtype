//go:build darwin

package speech

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// choosePort returns preferred if nothing is listening there, otherwise a
// free port the OS picks.
//
// Why we pick the port ourselves: the helper can't reliably tell us when
// its port is taken. It starts listening asynchronously and prints "ready"
// regardless. Tested: pointed at a port Bedrock Panel's own speech helper
// already held, it said ready and listened on nothing.
func choosePort(host string, preferred int) (int, error) {
	if preferred > 0 {
		if l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(preferred))); err == nil {
			l.Close()
			return preferred, nil
		}
	}
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0")) // 0 = "any free port"
	if err != nil {
		return 0, fmt.Errorf("speech: no free port on %s: %w", host, err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// probe asks the server at addr to "describe" itself over Wyoming and
// checks the answer is our helper ("macos-speech"), not some other server
// that grabbed the port in the meantime.
func probe(addr string, timeout time.Duration) error {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return fmt.Errorf("speech: helper not answering on %s: %w", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	if _, err := conn.Write([]byte(`{"type":"describe"}` + "\n")); err != nil {
		return fmt.Errorf("speech: probe write: %w", err)
	}
	r := bufio.NewReader(conn)
	for {
		typ, data, err := readEvent(r)
		if err != nil {
			return fmt.Errorf("speech: probe read: %w", err)
		}
		if typ != "info" {
			continue
		}
		if !strings.Contains(string(data), `"macos-speech"`) {
			return fmt.Errorf("speech: something else is answering on %s", addr)
		}
		return nil
	}
}

// readEvent reads one Wyoming event (header line, optional data block,
// optional payload) and returns its type and data JSON. The same framing
// as transcriber.go's readEvent; repeated here so this package stands alone.
func readEvent(r *bufio.Reader) (typ string, data []byte, err error) {
	line, err := r.ReadBytes('\n')
	if err != nil {
		return "", nil, err
	}
	var h struct {
		Type          string          `json:"type"`
		Data          json.RawMessage `json:"data"`
		DataLength    int             `json:"data_length"`
		PayloadLength int             `json:"payload_length"`
	}
	if err := json.Unmarshal(line, &h); err != nil {
		return "", nil, fmt.Errorf("bad header %q: %w", line, err)
	}
	data = h.Data
	if h.DataLength > 0 {
		data = make([]byte, h.DataLength)
		if _, err := io.ReadFull(r, data); err != nil {
			return "", nil, err
		}
	}
	if h.PayloadLength > 0 {
		if _, err := io.CopyN(io.Discard, r, int64(h.PayloadLength)); err != nil {
			return "", nil, err
		}
	}
	return h.Type, data, nil
}
