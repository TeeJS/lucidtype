# Speech to text on this PC (Windows): charter

Approved by T.J. on 2026-12-18 ("Let's go ahead with your proposals written"; proposal artifact v2).
Later decisions he made the same day: **ship the two engine DLLs with LucidType** (they stay unloaded
until the setting is on), and **the portable version becomes a zip** ("Ship as a zip").

## 1. The one thing it must do
Dictation without a speech server: Settings → Dictation → Speech to text → **On this PC**, pick a model,
press Download, Save. From then on LucidType turns speech into text itself, on the CPU, no GPU needed.

## 2. What would be wrong without it
- It must be **inside lucidtype.exe**, not a helper program (T.J.: "I wanted it integrated into LucidType").
- **Off costs nothing:** no engine in memory and almost no change in program size when the setting is off.
- The best CPU model, efficient and quick: **Parakeet TDT 0.6B v3** (int8) by default, plus a light
  English model, **Parakeet TDT 110M**, for smaller PCs. Picked after measuring (below).

## 3. Off-limits
- A separate speech program or a local server/port (EDR, and it's not "integrated").
- Linking the engine into the exe at startup (that loads 22 MB of DLLs for everyone).
- Downloading or running code at runtime. The DLLs ship signed with LucidType; only model **data** is downloaded.

## 4. Where it lives
- Code: `speech_local_windows.go` (runtime loader, cgo shim, crash marker), `speech_models.go` (catalog,
  download, SHA-256 check, unpack; tested on every OS), `speech_windows.go` (engine seam + download manager),
  `speech_ui_windows.go` (Settings), `setup_windows.go` (first-run choice).
- Engine: `sherpa-onnx-c-api.dll` + `onnxruntime.dll` (k2-fsa sherpa-onnx v1.13.8, Apache-2.0 / MIT),
  next to lucidtype.exe. Fetched by `packaging/windows/fetch-speech-engine.ps1`, signed in CI, and their
  SHA-256 baked into the release exe (`-X main.speechEngineSHA256=…`), checked before loading.
- Models: `%LOCALAPPDATA%\lucidtype\speech-models\`, SHA-256 checked, unpacked only the 4 files needed.
- **Model source: approved by T.J. 2026-12-18 ("Push the tag").** Our own fixed pre-release `speech-models-v1`
  on this repo, filled by `.github/workflows/speech-models.yml` from k2-fsa's archives after checking pinned
  hashes. Why: k2-fsa replaces files in place (their Parakeet v3 archive changed size since tts-stt-windows
  recorded it), which would break a pinned hash. The URL is one constant (`speechModelsBaseURL`). Published
  2026-12-18 (run 50401564079); both files match the pinned SHA-256.

## 5. How it works
- **Loaded only when needed:** `LoadLibraryExW` + `GetProcAddress` for 8 functions, `FreeLibrary` on off.
  The exe's import table has no engine DLL (checked with objdump).
- Model loads in the background at start (if chosen and downloaded), when Save turns it on, or when a
  download finishes. Switching models swaps; switching off unloads (DLLs leave the process; checked).
- Threads = half the CPUs, 1..8 (12 threads measured slower than 6 on TJS-DELL).
- Audio goes in at the recorder's 48 kHz; the engine resamples.
- **Crash marker:** `speech-engine-in-use` in the data folder while loading/transcribing. If LucidType died
  there, the next start switches back to the server and opens Settings → Dictation with a notice.
- Settings shows only what applies: server rows and Language hide for On this PC; model, status,
  Download/Cancel/Delete and progress show only then; missing engine files → a note and a button to the
  releases page. Save is refused while On this PC has no model downloaded or downloading.

## 6. Measured (TJS-DELL, 6 threads)
| | Load | Memory while on | Speed (20 s clip) |
|---|---|---|---|
| Parakeet v3 | 5.3 s | ~700–840 MB | 2.6 s |
| Parakeet 110M | 2.0 s | ~190–330 MB | 1.0 s |
| Off | — | +0 MB | — |
The speech server is about 3× faster (14 s chunk: 0.68 s vs ~2.1 s with v3). Exe size: +192 KB.
Installer and zip: +~8 MB compressed for the DLLs.

## 7. Done when
- Unit tests pass (download/hash/unpack, UI states, crash marker, hash check).
- Live test (`LUCIDTYPE_LIVE_SPEECH=1`, `speech_local_live_windows_test.go`) passes: download, load,
  48 kHz transcription with both models, unload. **Passed 2026-12-18.**
- Hands-on by T.J. (not done by an agent): all four dictation modes with On this PC; the work PC with EDR;
  turning it off and on in Settings; the first-run choice.

## Not in scope / later
- Mac: no (Apple speech exists). Linux: worth it later.
- The uninstaller leaves `%LOCALAPPDATA%\lucidtype\speech-models` (it may run as another admin account);
  Settings' Delete button removes a model.
