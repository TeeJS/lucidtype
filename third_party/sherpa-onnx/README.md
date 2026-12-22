# sherpa-onnx C API header

`c-api.h` is copied unchanged from sherpa-onnx **v1.13.8**, by way of the Go module
`github.com/k2-fsa/sherpa-onnx-go-windows@v1.13.8`. It is licensed under Apache-2.0 (`LICENSE`).

LucidType uses this header only for the C structs and function signatures. It does **not** link
sherpa-onnx. `speech_local_windows.go` loads `sherpa-onnx-c-api.dll` (and, through it,
`onnxruntime.dll`) at run time, and only when the user picks "On this PC" for speech-to-text.

**Keep the header and the DLLs on the same version.** The struct layouts in this file must match
the DLLs exactly. The release workflow takes the DLLs from the same module version
(`SHERPA_VERSION` in `packaging/windows/fetch-speech-engine.ps1`). To upgrade, change that
version and copy the new `c-api.h` here in the same commit.
