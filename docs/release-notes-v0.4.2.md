# LucidType v0.4.2

## Your first words aren't cut off any more (Windows)

- LucidType now keeps the microphone open between recordings and holds the last half second in memory, so a recording starts with what you said just before you pressed the key. That audio is thrown away unless you press.
- Windows shows the microphone as in use while LucidType runs, and may not go to sleep on its own. The mic closes while the PC is locked. To turn this off, untick **Keep the microphone open between recordings** on the Audio tab of Settings.

## Other dictation changes

- Recording continues for a moment after you stop, so the last word isn't clipped.
- A space is added after everything dictation pastes, so your next sentence doesn't run into it.
- Cleanup's standard prompt now adds question marks to questions worded as statements, and spells out "'cause", "gotta", "gonna", "wanna" and "kinda". **If you have edited your Cleanup prompt, it is left as you wrote it**; add the rules yourself if you want them. Raw mode doesn't use the AI, so it types what the speech server heard.

## Speech to text without a server (Windows)

- **New: Speech to text: On this PC.** Choose it in setup or in **Settings → Dictation → Speech to text**, pick a model, press **Download**, then **Save**. LucidType then turns your speech into text itself, on the processor. No speech server and no graphics card needed.
- **Two models:** **Parakeet v3** (the default, 488 MB download, 25 European languages, detected as you speak) and **Parakeet 110M** (108 MB, English only, about 3 times faster, for older or smaller PCs). The download is checked before it is used, and **Delete** in the same place removes it.
- **Memory:** about 840 MB while it's on with Parakeet v3, about 330 MB with Parakeet 110M, and **nothing while it's off**: the speech engine isn't loaded until you turn this on, and switching it off unloads it.
- **Speed:** 20 seconds of speech takes about 2.6 s with Parakeet v3 and about 1 s with Parakeet 110M (measured on a 12-thread laptop). A speech server on a good machine is still about 3 times faster.
- **The portable version is now a zip** (`lucidtype-windows-portable.zip`): `lucidtype.exe` plus the two speech-engine files, all code-signed. Keep the three together. `lucidtype.exe` on its own still works with a speech server.
- If the speech engine ever crashes LucidType, the next start switches back to your speech server and opens Settings to tell you.

## Faster Cleanup and Rewrite with Claude

- **Claude answers in about a second instead of about four** (Windows). LucidType now keeps one Claude Code running in the background while it is open, instead of starting a new one for every request. It uses about 160 MB of memory and closes when LucidType closes.
- **New setting: Model**, right under **AI** on the Cleanup and Rewrite tabs of Settings when Claude is chosen. One model for both Cleanup and Rewrite:
  - **Haiku** (the default): fastest, about 0.7 s. In testing it was as fast as a local AI and made fewer mistakes than one. Measured in the finished build: 20 cleanups, typical 0.64 s, slowest 1.21 s.
  - **Sonnet**: about 1 s, and the most accurate in testing.
  - **Claude Code's own default**: what LucidType used before. Slowest.
- Before this release LucidType used whatever model you last picked inside Claude Code. If Cleanup felt slow with Claude, that was why.
- **Mac and Linux** get the model setting too. They still start Claude for each request for now, so the gain there is smaller.

## Codex (ChatGPT) for Cleanup and Rewrite: fixed, and somewhat faster

- **Fixed: "The model is not supported when using Codex with a ChatGPT account."** LucidType offered models that your installed Codex is not allowed to use, so every Cleanup failed. The **Model** list (right under **AI** on the Cleanup and Rewrite tabs of Settings, when ChatGPT is chosen) now comes from the Codex that LucidType actually runs, so it only shows models that work.
- **A saved model that Codex refuses no longer stops you.** That request is answered by Codex's own default model. The review window says so and has a **Choose a Codex model** button that opens Settings on the right tab. In the hands-free dictation modes a notice says so and Settings opens once, after your text is pasted.
- **New choice: Codex's own default**, first in the Model list. It always works, and it is what LucidType now uses when no model is saved.
- **Faster:** a request takes about 5 seconds instead of 7 to 11 (measured: three of each, taking turns, 4.9 s against 10.9 s on average). LucidType now runs Codex without your Codex plugins, MCP servers and coding settings, and with a one-line instruction instead of Codex's long coding-agent instructions. Your Codex sign-in is used as before, and your Codex settings are not changed.
- **Codex is still the slowest choice.** About half of those 5 seconds is OpenAI answering, which LucidType can't shorten. For speed, pick Claude or your own AI server.

## Dictation: no more lost speech

- **Fixed: hands-free dictation sometimes kept only a small part of what you said**, or nothing ("nothing said; nothing pasted"). LucidType measures the room's background noise in the first fifth of a second of a recording. If you were already talking, it took your voice for background noise and then treated most of your speech as silence. It now reads the room from the quietest moments of that start, and a "background" too loud to be a room is ignored. This applies to every dictation mode.
- **Hands-free sends whole sentences to the speech server.** A piece now ends at a 1-second pause instead of at every short one, so the speech server no longer gets one-word scraps. Past 15 seconds your usual pause ends the piece, and at 20 seconds it is cut regardless, because speech servers handle only about 20 to 30 seconds at a time. Live at pauses and the LucidType window work as before: text still appears as you talk.
- **A stray "Yeah" or "Yes" is no longer typed.** Speech servers sometimes turn a breath or a click into one. A sentence that contains one ("Yes, send it.") is kept.

## Good to know

- Each request is still sent to Claude on its own. LucidType wipes Claude's memory after every answer and checks that it worked; if anything looks wrong it starts a fresh Claude for that request.
- Rewrite's prompts are unchanged.
- If your Codex is set up to use another provider (a company proxy, Azure, a local server), LucidType keeps using your Codex settings so that still works. The plugin and instruction savings still apply.
- **The first request after a break can be much slower if Codex is installed on a hard disk** that goes to sleep (a USB drive, for example). Codex is one 284 MB program, and Windows has to read it again: measured 16 seconds on a USB hard disk against 6 on an SSD. Installing Codex on your SSD fixes it; LucidType can't.
- The one-line instruction can be changed with `codex_instructions` in `config.json`. There is no need to: your Cleanup and Rewrite prompts are sent as before.
- **When Cleanup or Rewrite fails for a reason you fix in Settings** (the AI took longer than its time limit, the AI isn't set up, or its program isn't installed), the error now comes with a button that opens the right Settings tab. In the hands-free modes your words are still pasted as spoken, and Settings opens on that tab afterwards.
- **A "yes" or "yeah" said entirely on its own, between pauses, is dropped too** (see Dictation above). Type that one.
