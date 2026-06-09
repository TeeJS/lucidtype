# LucidType — Project Charter

Per the working agreement, agree this before building. **Signed off by T.J. — 2026-06-02.** All five open decisions are resolved (see bottom).

> **Shipped (2026-06-03):** cleanup mode (Ctrl+Shift+\`), rewrite mode (Ctrl+Alt+\` — styles Professional/Concise/Confident/Custom, own model), the **review/editing window** (gates every cleanup/rewrite; live style selector + Refine), and a dictation reliability fix (serial transcription + silence-hallucination filter, also upstreamed to FreeWhisper). All on `main`. **No open feature task.**
>
> **Shipped (2026-06-09, PRs #10–#11, field-tested):** the Apply paste **preserves the selection's leading/trailing whitespace** (the trailing-newline-eaten bug), and the review window's original pane shows a **word-level diff** — words the proposal changes/removes render bold red. See the editing-window section below for the diff's known blind spot.

## 1. The one thing this must do
Let me **select text in ANY Windows app, press a hotkey, and get a cleaned-up version back in place** — without leaving the app I'm in. (Plus: keep FreeWhisper's dictation working unchanged.)

## 2. What would be wrong if we shipped "working" software without it
- If it only worked in *some* apps, it fails the core promise — it **must be program-agnostic** (Outlook, Teams, browsers, editors).
- If a cleanup pass could **silently corrupt or lose my original text**, that's unacceptable — a failed/declined cleanup must leave the original intact, and (Phase 2) I must be able to **review before applying**.

## 3. Explicitly off-limits as workarounds (anti-goals)
- **Live/as-you-type interception via a global keyboard hook** — EDR/keylogger profile; off the table.
- **"Just paste into a separate scratch app and copy it back"** — defeats the in-place, in-context goal.
- **Standing up a new GPU-resident model** — no spare VRAM; must use the **existing litellm endpoint** (CPU/RAM are fine).
- **Cloud services.**

## 4. Deployment target + backup
- Windows 10/11 x64, single self-contained `.exe` (inherits FreeWhisper's build).
- Cleaner = local LLM via **litellm** at `https://lite.schmitzplex.com/` (homelab; NOT Rosie / no extra VRAM), spoken to over the **OpenAI-compatible** API so the model is swappable without code changes.
- Backup = this git repo (`github.com/TeeJS/lucidtype`).

## 5. How we'll verify it's done
- **Phase 1:** Highlight a messy sentence in Outlook, Teams, and a browser; press the cleanup hotkey; the cleaned text replaces the selection in each. Dictation still works unchanged.
- **Phase 2:** A review window shows original (top) + editable proposed (bottom); Apply (button/hotkey) replaces the selection; Cancel leaves it untouched.

## Resolved decisions (signed off 2026-06-02)
1. **Engine for v1:** LLM-via-litellm, built behind a pluggable `Cleaner` interface so other engines (e.g. LanguageTool) can slot in later. ✅
2. **Endpoint/model:** litellm at `https://lite.schmitzplex.com/`, called over the **OpenAI-compatible** API (`/chat/completions`). Current model: `glm-4.7-flash`, but the model name is **config-driven** so it can be changed at will without recompiling. ✅
3. **Phase-1 default behavior:** **paste-in-place immediately** (no review gate in Phase 1). We will exercise it with **test data only** until functionality is trusted; the review window is Phase 2. ✅
4. **Cleanup hotkey chord:** **Ctrl+Shift+\`** — pairs with dictation's Ctrl+\` and backtick rarely collides with app shortcuts. Configurable in `config.json` / Settings GUI (restart to apply, like the dictation hotkey). ✅
5. **LLM system prompt:** **fix grammar only**, preserve the author's voice (~80%). The prompt is **user-editable without recompiling** — exposed in config (file) and/or the Settings GUI — so it can be tuned freely. ✅

### Notes carried into Phase 1
- **Clipboard race (DLP/EDR):** the copy→clean→paste-over flow leans on the clipboard; default to leaving our cleaned text on the clipboard (don't restore the prior contents) per the FreeWhisper lesson.
- **Failure = original intact:** if the cleaner errors, times out, or returns empty, do nothing — the user's selection must survive untouched (the paste-in-place default still must not destroy text on failure).

---

## Editing window (review before apply) — SHIPPED (2026-06-03)

**Replaced** the immediate paste-over: both cleanup and rewrite now open a modal review window (`review.go`) — **original (read-only) / proposed (editable) / Refine / Apply / Cancel** — with a **selector row** (Cleanup / Professional / Concise / Confident / Custom) that re-transforms the *original* live when switched, and a **Refine** button that reprocesses the *current edited* text with the selected style. The flow is `runReviewFlow` (cleanup.go); `transformText(option, text)` is the per-option LLM call the window invokes; on Apply we restore focus to the source window and paste over the selection.

**Decisions (resolved):** always-review (no toggle); both modes; Apply = button + Ctrl+Enter; Cancel = button + Esc; the window replaces auto-paste; preset prompts stay in `config.json` / `rewrite_prompts.json`, Custom in the UI.

**Lessons banked** (see `CLAUDE.md` → "Lessons learned"): foreground a background-process window via a z-order toggle (`bringToFront`) + `AttachThreadInput` rather than `SetForegroundWindow`; normalize `\n`→`\r\n` for walk EDIT controls (`toCRLF`); the modal loop swallows Enter for non-edit controls, so park focus in the edit box for Ctrl+Enter.

**Known limitation:** apps that clear the selection on focus loss get insert-at-cursor instead of replace on Apply (a clipboard-paste limitation; Notepad/Word/Outlook replace correctly).

### Diff coloring (added 2026-06-09, PR #11)
The original pane highlights every word the current proposal changes or removes in **bold red** (word-level LCS, `diff.go`; rendered by a hosted RichEdit, `richtext.go`; recolored on every selector switch / Refine). **Known blind spot (by design):** pure *additions* have no original word to color, so an additive rewrite (common with Custom prompts) shows no red — T.J. reviewed this and chose to keep it. The pre-scoped fix is **"Option B"**: render additions (dark green + bold) in the *Proposed* pane, recoloring only when a result lands since that box is editable. Build it when T.J. asks — the design discussion is already settled.
