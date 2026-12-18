package main

// speech_models.go: the speech models LucidType can download for
// "speech-to-text on this PC" (Windows), and the code that downloads,
// checks and unpacks them. Pure Go, no platform code, so it is tested on
// every OS (speech_models_test.go).
//
// Where the files come from: our own GitHub release (speechModelsBaseURL),
// which holds verified copies of k2-fsa's sherpa-onnx model archives. We
// don't download from k2-fsa directly because they replace files in place:
// on 2026-12-18 their Parakeet v3 archive no longer matched the size that
// was recorded for it a few weeks earlier, and a pinned hash would have
// started failing for everyone. Our copy only changes when we change it.
//
// What is checked: the archive's size and SHA-256 BEFORE anything is
// unpacked. Then only the files the model needs are unpacked (no README,
// no test clips), and only after all of that does the model folder appear
// under its real name. A half-finished download never looks installed.

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// speechModelsBaseURL is where the model archives are downloaded from.
// LUCIDTYPE_SPEECH_MODELS_URL overrides it (testing only).
const speechModelsBaseURL = "https://github.com/TeeJS/lucidtype/releases/download/speech-models-v1/"

// speechModel is one model the user can pick under Settings → Dictation →
// On this PC.
type speechModel struct {
	ID       string   // saved in config.json as speech_model
	Label    string   // what the dropdown shows
	Archive  string   // file name in the release
	Dir      string   // folder the archive unpacks to (and its name on disk)
	Size     int64    // archive bytes
	SHA256   string   // of the archive
	Files    []string // the files the model needs, inside Dir
	MemoryMB int      // measured: memory in use while it's loaded and transcribing
	Langs    string   // shown under the dropdown
}

// speechModels: the default (best) first. Measured on TJS-DELL, 2026-12-18,
// 6 threads, Parakeet v3 against Parakeet 110M on the same clips: both were
// word-perfect on clean English; v3 ran about 8x real time, 110M about 20x.
// Moonshine base was as fast as 110M but needs a second loader, so it isn't
// offered.
var speechModels = []speechModel{
	{
		ID:       "parakeet-v3",
		Label:    "Parakeet v3: best (488 MB download)",
		Archive:  "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8.tar.bz2",
		Dir:      "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8",
		Size:     488251891,
		SHA256:   "a2bc508667e1016024d4a335627c1f3d866a0b9e70a2279fed299b18e756e3d1",
		Files:    []string{"encoder.int8.onnx", "decoder.int8.onnx", "joiner.int8.onnx", "tokens.txt"},
		MemoryMB: 840,
		Langs:    "25 European languages, detected as you speak",
	},
	{
		ID:       "parakeet-110m-en",
		Label:    "Parakeet 110M: light, English only (108 MB download)",
		Archive:  "sherpa-onnx-nemo-parakeet_tdt_transducer_110m-en-36000-int8.tar.bz2",
		Dir:      "sherpa-onnx-nemo-parakeet_tdt_transducer_110m-en-36000-int8",
		Size:     108035095,
		SHA256:   "f628312e9fdf8686374cb01a69425c41732529d540860311f16f37cbc32cfe9b",
		Files:    []string{"encoder.int8.onnx", "decoder.int8.onnx", "joiner.int8.onnx", "tokens.txt"},
		MemoryMB: 330,
		Langs:    "English only. About 3 times faster than Parakeet v3; for older or smaller PCs",
	},
}

// defaultSpeechModel is the model "On this PC" starts with.
const defaultSpeechModel = "parakeet-v3"

// speechModelByID finds a model; an unknown or empty id gives the default,
// so a config.json from a later version still works.
func speechModelByID(id string) speechModel {
	for _, m := range speechModels {
		if m.ID == id {
			return m
		}
	}
	return speechModels[0]
}

// speechModelInstalled: the model's folder exists and holds every file it
// needs. (The folder only gets its real name once everything was checked.)
func speechModelInstalled(root string, m speechModel) bool {
	if root == "" {
		return false
	}
	for _, f := range m.Files {
		fi, err := os.Stat(filepath.Join(root, m.Dir, f))
		if err != nil || fi.IsDir() || fi.Size() == 0 {
			return false
		}
	}
	return true
}

// removeSpeechModel deletes a downloaded model (Settings' Delete button).
// Only that model's own folder, under root.
func removeSpeechModel(root string, m speechModel) error {
	if root == "" || m.Dir == "" {
		return errors.New("no models folder")
	}
	return os.RemoveAll(filepath.Join(root, m.Dir))
}

// speechHTTPClient downloads the models. A seam: the tests give it a fake
// transport, so they need no network and open no port.
var speechHTTPClient = &http.Client{}

// speechDownloadProgress reports bytes done of total. Called a few times a
// second at most, from the download's goroutine.
type speechDownloadProgress func(done, total int64)

// errSpeechModelChecksum: the download finished but isn't the file we
// expect (changed, damaged or swapped). Nothing is unpacked.
var errSpeechModelChecksum = errors.New("the downloaded model doesn't match the expected file, so it wasn't used")

// installSpeechModel downloads m from baseURL into root, checks it, and
// unpacks the files it needs. Cancel ctx to stop it; nothing is left behind.
func installSpeechModel(ctx context.Context, root, baseURL string, m speechModel, progress speechDownloadProgress) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	archive := filepath.Join(root, m.ID+".download")
	defer os.Remove(archive)
	if err := downloadSpeechArchive(ctx, baseURL+m.Archive, archive, m, progress); err != nil {
		return err
	}
	tmp := filepath.Join(root, m.Dir+".unpacking")
	os.RemoveAll(tmp)
	if err := unpackSpeechModel(ctx, archive, tmp, m); err != nil {
		os.RemoveAll(tmp)
		return fmt.Errorf("unpacking the model: %w", err)
	}
	final := filepath.Join(root, m.Dir)
	os.RemoveAll(final) // an earlier, incomplete copy
	if err := os.Rename(tmp, final); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	return nil
}

// downloadSpeechArchive saves url to dest, hashing as it goes, and fails
// unless both the size and the SHA-256 match m.
func downloadSpeechArchive(ctx context.Context, url, dest string, m speechModel, progress speechDownloadProgress) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := speechHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the download server answered %s", resp.Status)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	var done int64
	last := time.Time{}
	buf := make([]byte, 256*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			h.Write(buf[:n])
			done += int64(n)
			if done > m.Size {
				return errSpeechModelChecksum // bigger than it should be: stop now
			}
			if progress != nil && time.Since(last) > 250*time.Millisecond {
				progress(done, m.Size)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if progress != nil {
		progress(done, m.Size)
	}
	if done != m.Size || hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
		return errSpeechModelChecksum
	}
	return f.Sync()
}

// unpackSpeechModel extracts only m.Files from the .tar.bz2 into dest
// (flat), and fails if any of them is missing.
func unpackSpeechModel(ctx context.Context, archive, dest string, m speechModel) error {
	want := map[string]bool{}
	for _, f := range m.Files {
		want[f] = true
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	tr := tar.NewReader(bzip2.NewReader(f))
	got := map[string]bool{}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		// Only "<Dir>/<file>" entries we asked for. The name is matched,
		// never used as a path, so an entry can't write outside dest.
		name := path.Clean(hdr.Name)
		dir, base := path.Split(name)
		if strings.TrimSuffix(dir, "/") != m.Dir || !want[base] || got[base] {
			continue
		}
		out, err := os.Create(filepath.Join(dest, base))
		if err != nil {
			return err
		}
		_, cerr := io.Copy(out, tr)
		if err := out.Close(); cerr == nil {
			cerr = err
		}
		if cerr != nil {
			return cerr
		}
		got[base] = true
	}
	for _, f := range m.Files {
		if !got[f] {
			return fmt.Errorf("the archive has no %s", f)
		}
	}
	return nil
}

// speechModelsURL is the download base, honoring the test override.
func speechModelsURL() string {
	if u := strings.TrimSpace(os.Getenv("LUCIDTYPE_SPEECH_MODELS_URL")); u != "" {
		if !strings.HasSuffix(u, "/") {
			u += "/"
		}
		return u
	}
	return speechModelsBaseURL
}

// pcm16ToFloat turns the recorder's 16-bit little-endian mono PCM into the
// -1..1 floats the speech engine takes.
func pcm16ToFloat(pcm []byte) []float32 {
	out := make([]float32, len(pcm)/2)
	for i := range out {
		out[i] = float32(int16(uint16(pcm[2*i])|uint16(pcm[2*i+1])<<8)) / 32768
	}
	return out
}
