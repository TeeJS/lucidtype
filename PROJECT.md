# LucidType — Project Charter

Per the working agreement, agree this before building. **Draft — needs T.J.'s sign-off**, and the *Open decisions* at the bottom resolved early.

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
- Cleaner = local LLM via **litellm** on the homelab (NOT Rosie / no extra VRAM).
- Backup = this git repo (`github.com/TeeJS/lucidtype`).

## 5. How we'll verify it's done
- **Phase 1:** Highlight a messy sentence in Outlook, Teams, and a browser; press the cleanup hotkey; the cleaned text replaces the selection in each. Dictation still works unchanged.
- **Phase 2:** A review window shows original (top) + editable proposed (bottom); Apply (button/hotkey) replaces the selection; Cancel leaves it untouched.

## Open decisions to resolve early
1. **Engine for v1:** confirm LLM-via-litellm, built behind a pluggable `Cleaner` interface (so LanguageTool can slot in later).
2. **The litellm endpoint/model**, and GPU- vs CPU-served (sets latency, and whether v1 defaults to paste-in-place or review-first).
3. **Phase-1 default behavior:** paste-in-place immediately, or always review first? (Lean: review-first until trust is built.)
4. **The cleanup hotkey chord** (dictation defaults to Ctrl+\`).
5. **The LLM system prompt** — fix-grammar-only vs. rewrite-for-clarity; how hard to preserve voice/tone.
