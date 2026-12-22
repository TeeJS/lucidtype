package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// fakeTransport serves one body for any request, so the download tests need
// no network and open no port.
type fakeTransport struct {
	body   []byte
	status int
}

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	st := f.status
	if st == 0 {
		st = http.StatusOK
	}
	return &http.Response{StatusCode: st, Status: http.StatusText(st), Body: io.NopCloser(bytes.NewReader(f.body)), Request: r}, nil
}

func fixtureModel(t *testing.T) (speechModel, []byte) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "speech-model-fixture.tar.bz2"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return speechModel{
		ID: "fixture", Archive: "fixture.tar.bz2", Dir: "fixture-model",
		Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]),
		Files: []string{"encoder.int8.onnx", "decoder.int8.onnx", "joiner.int8.onnx", "tokens.txt"},
	}, b
}

func withTransport(t *testing.T, ft fakeTransport) {
	t.Helper()
	old := speechHTTPClient
	speechHTTPClient = &http.Client{Transport: ft}
	t.Cleanup(func() { speechHTTPClient = old })
}

func TestInstallSpeechModelUnpacksOnlyWhatItNeeds(t *testing.T) {
	m, body := fixtureModel(t)
	withTransport(t, fakeTransport{body: body})
	root := t.TempDir()
	var lastDone, lastTotal int64
	err := installSpeechModel(context.Background(), root, "https://example.invalid/", m, func(d, tot int64) { lastDone, lastTotal = d, tot })
	if err != nil {
		t.Fatal(err)
	}
	if !speechModelInstalled(root, m) {
		t.Fatal("model not reported installed")
	}
	if lastDone != m.Size || lastTotal != m.Size {
		t.Fatalf("final progress %d/%d, want %d/%d", lastDone, lastTotal, m.Size, m.Size)
	}
	entries, _ := os.ReadDir(filepath.Join(root, m.Dir))
	if len(entries) != len(m.Files) {
		t.Fatalf("unpacked %d entries, want only the %d model files", len(entries), len(m.Files))
	}
	if b, _ := os.ReadFile(filepath.Join(root, m.Dir, "joiner.int8.onnx")); string(b) != "JOIN" {
		t.Fatalf("joiner content %q", b)
	}
	left, _ := os.ReadDir(root)
	if len(left) != 1 {
		t.Fatalf("leftovers in the models folder: %v", left)
	}
}

func TestInstallSpeechModelRejectsAChangedFile(t *testing.T) {
	m, body := fixtureModel(t)
	bad := append([]byte{}, body...)
	bad[len(bad)-1] ^= 0xff // same size, different content
	withTransport(t, fakeTransport{body: bad})
	root := t.TempDir()
	err := installSpeechModel(context.Background(), root, "https://example.invalid/", m, nil)
	if !errors.Is(err, errSpeechModelChecksum) {
		t.Fatalf("want the checksum error, got %v", err)
	}
	if speechModelInstalled(root, m) {
		t.Fatal("a file that failed the check must not be installed")
	}
	if left, _ := os.ReadDir(root); len(left) != 0 {
		t.Fatalf("leftovers after a failed download: %v", left)
	}
}

func TestInstallSpeechModelRejectsWrongSize(t *testing.T) {
	m, body := fixtureModel(t)
	withTransport(t, fakeTransport{body: append(body, 0)})
	if err := installSpeechModel(context.Background(), t.TempDir(), "https://example.invalid/", m, nil); !errors.Is(err, errSpeechModelChecksum) {
		t.Fatalf("longer file: want the checksum error, got %v", err)
	}
	withTransport(t, fakeTransport{body: body[:len(body)-5]})
	if err := installSpeechModel(context.Background(), t.TempDir(), "https://example.invalid/", m, nil); !errors.Is(err, errSpeechModelChecksum) {
		t.Fatalf("shorter file: want the checksum error, got %v", err)
	}
}

func TestInstallSpeechModelHTTPError(t *testing.T) {
	m, _ := fixtureModel(t)
	withTransport(t, fakeTransport{status: http.StatusNotFound})
	root := t.TempDir()
	if err := installSpeechModel(context.Background(), root, "https://example.invalid/", m, nil); err == nil {
		t.Fatal("a 404 must fail")
	}
	if speechModelInstalled(root, m) {
		t.Fatal("installed after a 404")
	}
}

func TestUnpackFailsWhenAFileIsMissing(t *testing.T) {
	m, body := fixtureModel(t)
	m.Files = append(m.Files, "not-in-archive.onnx")
	sum := sha256.Sum256(body)
	m.SHA256 = hex.EncodeToString(sum[:])
	withTransport(t, fakeTransport{body: body})
	root := t.TempDir()
	if err := installSpeechModel(context.Background(), root, "https://example.invalid/", m, nil); err == nil {
		t.Fatal("a model missing a file must fail")
	}
	if speechModelInstalled(root, m) {
		t.Fatal("incomplete model reported installed")
	}
}

func TestRemoveSpeechModel(t *testing.T) {
	m, body := fixtureModel(t)
	withTransport(t, fakeTransport{body: body})
	root := t.TempDir()
	if err := installSpeechModel(context.Background(), root, "https://example.invalid/", m, nil); err != nil {
		t.Fatal(err)
	}
	if err := removeSpeechModel(root, m); err != nil {
		t.Fatal(err)
	}
	if speechModelInstalled(root, m) {
		t.Fatal("still installed after removal")
	}
}

func TestSpeechModelByIDFallsBackToDefault(t *testing.T) {
	if speechModelByID("parakeet-110m-en").ID != "parakeet-110m-en" {
		t.Fatal("known id not found")
	}
	if speechModelByID("").ID != defaultSpeechModel || speechModelByID("from-the-future").ID != defaultSpeechModel {
		t.Fatal("unknown id must give the default")
	}
	if speechModels[0].ID != defaultSpeechModel {
		t.Fatal("the default must be listed first")
	}
}

func TestPCM16ToFloat(t *testing.T) {
	got := pcm16ToFloat([]byte{0x00, 0x00, 0xff, 0x7f, 0x00, 0x80, 0x01})
	if len(got) != 3 || got[0] != 0 || got[1] < 0.9999 || got[2] != -1 {
		t.Fatalf("got %v", got)
	}
}

func TestSpeechModelsURLOverride(t *testing.T) {
	t.Setenv("LUCIDTYPE_SPEECH_MODELS_URL", "https://example.invalid/x")
	if speechModelsURL() != "https://example.invalid/x/" {
		t.Fatal(speechModelsURL())
	}
	t.Setenv("LUCIDTYPE_SPEECH_MODELS_URL", "")
	if speechModelsURL() != speechModelsBaseURL {
		t.Fatal("default URL not used")
	}
}
