# LucidType v0.4.2

## Faster Cleanup and Rewrite with Claude

- **Claude answers in about a second instead of about four** (Windows). LucidType now keeps one Claude Code running in the background while it is open, instead of starting a new one for every request. It uses about 160 MB of memory and closes when LucidType closes.
- **New setting: Model**, right under **AI** on the Cleanup and Rewrite tabs of Settings when Claude is chosen. One model for both Cleanup and Rewrite:
  - **Haiku** (the default): fastest, about 0.7 s. In testing it was as fast as a local AI and made fewer mistakes than one. Measured in the finished build: 20 cleanups, typical 0.64 s, slowest 1.21 s.
  - **Sonnet**: about 1 s, and the most accurate in testing.
  - **Claude Code's own default**: what LucidType used before. Slowest.
- Before this release LucidType used whatever model you last picked inside Claude Code. If Cleanup felt slow with Claude, that was why.
- **Mac and Linux** get the model setting too. They still start Claude for each request for now, so the gain there is smaller.

## Good to know

- Each request is still sent to Claude on its own. LucidType wipes Claude's memory after every answer and checks that it worked; if anything looks wrong it starts a fresh Claude for that request.
- Your prompts are unchanged.
