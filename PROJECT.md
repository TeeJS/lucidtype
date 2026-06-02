# LucidType — Project Charter

Per the working agreement, agree this before building. **Signed off by T.J. — 2026-06-02.** All five open decisions are resolved (see bottom).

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
