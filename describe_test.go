package main

import "testing"

func TestDescribeLabel(t *testing.T) {
	cases := map[string]string{
		`{"asr":[{"name":"onnx-asr","models":[{"name":"nemo-parakeet-tdt-0.6b-v2"}]}]}`: "onnx-asr (nemo-parakeet-tdt-0.6b-v2)",
		`{"asr":[{"name":"faster-whisper","models":[{"name":"faster-whisper"}]}]}`:      "faster-whisper",
		`{"asr":[{"name":"","models":[{"name":"tiny"}]}]}`:                              "tiny",
		`{"tts":[]}`: "speech server",
		`garbage`:    "speech server",
	}
	for in, want := range cases {
		if got := describeLabel([]byte(in)); got != want {
			t.Errorf("describeLabel(%s) = %q, want %q", in, got, want)
		}
	}
}
