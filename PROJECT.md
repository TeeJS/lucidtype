# LucidType — Project Charter

Per the working agreement, agree this before building. **Signed off by T.J. — 2026-06-02.** All five open decisions are resolved (see bottom).

> **Shipped (2026-06-03):** cleanup mode (Ctrl+Shift+\`), rewrite mode (Ctrl+Alt+\` — styles Professional/Concise/Confident/Custom, own model), and a dictation reliability fix (serial transcription + silence-hallucination filter, also upstreamed to FreeWhisper). All on `main`. **Next: the editing window (section at bottom).**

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

## Editing window (review before apply) — NEXT, needs sign-off

**Goal:** optionally, instead of pasting the cleaned/rewritten text straight over the selection, show a small window — **original (top, read-only) / proposed (bottom, editable) / Apply / Cancel** — so the result can be reviewed and tweaked before it replaces the selection. Built with walk (like the Settings dialog). Reuses the existing copy→clean flow (`runReplaceSelection`); only the final paste-over step is gated behind the window. Applies to cleanup and/or rewrite.

### ⚠️ The hard part — flag and prototype first: focus & selection on Apply
The "paste over selection" trick depends on the selection staying active in the source app. A review window **steals focus**, and some apps drop the selection (or its highlight) on focus loss. So on **Apply** we must remember the source window (`GetForegroundWindow`) before showing the review window, then re-focus it (`SetForegroundWindow`) and `sendCtrlV`. **Risk:** if an app clears the selection on blur, Ctrl+V *inserts at the cursor* instead of *replacing*. This is the main technical risk — **prototype it first** against Notepad / Outlook / Teams / a browser to see what actually survives, before building the full UI. Mitigations to consider: re-establish the selection, or accept insert-at-cursor where selection isn't preserved.

### Open decisions (resolve before building)
1. **Trigger model:** a **config toggle** ("review before applying", per mode) so the *same* hotkey shows the window when enabled? A **separate hotkey/modifier** (e.g. hold an extra key) for review-on-demand? Or always-review for one mode but not the other?
2. **Which modes:** cleanup, rewrite, or both? (Rewrite is more transformative, so it benefits most.)
3. **Apply / Cancel keys:** Apply = button + a key (Ctrl+Enter?); Cancel = button + Esc. Confirm.
4. **Apply focus/selection approach:** decide after the prototype above shows what target apps preserve.
5. **Window behavior:** modal vs modeless; always-on-top; remember size/position; auto-size to the text.
