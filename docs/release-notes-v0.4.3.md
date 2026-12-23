# LucidType v0.4.3

**Updaters can tell betas apart now (Windows):** Installed apps shows the full version, such as 0.4.3-beta.1. Before, every beta showed the plain number, so an updater thought you already had the newest one. That is why this is 0.4.3 rather than another 0.4.2.

## Your clipboard comes back (new in 0.4.3-beta.6)

**Fixed: Restore previous clipboard after pasting lost copied images.** On Windows it now puts back images, files and formatted text, in every mode including Cleanup, Rewrite and the LucidType window, and waits a little longer (0.4 s) before doing so. Mac and Linux still restore plain text only.

## Optional extras (new in 0.4.3-beta.2)

Everything here is **off until you turn it on** in Settings, except the History search box.

- **Without AI** (General tab): remove "um" and "uh"; type a spoken "comma", "new line" or "new paragraph". New in 0.4.3-beta.5: "dot" joins words and numbers ("album dot update" becomes album.update; "one nine two dot one six eight" becomes 192.168), and stays a word in phrases such as "a red dot". Now and then it may join a "dot" you meant as a word.
- **Terminals** (General tab, Windows and Linux): paste with Ctrl+Shift+V.
- **Press Enter after pasting** (General tab, Windows and Linux), so a chat message sends itself.
- **Mute the PC's sound while recording** (Audio tab, Windows).
- **Stop phrase** (Dictation tab, hands-free): say it, then pause, to finish.
- **Send phrase** (Dictation tab, hands-free, Windows and Linux; new in 0.4.3-beta.4): say it at the end, such as "send it", to finish, paste without the phrase and press Enter. Enter is not pressed if something went wrong, so you can check the text first.
- **Rewrite phrase** (Dictation tab, hands-free): pick your own words, such as "rewrite this", and say them near the end ("... rewrite this, politely") to restyle what you said. Changed in 0.4.3-beta.3: the phrase is yours to choose; if the Rewrite AI fails, everything you said is pasted (before, the words after the phrase were lost); and the stop phrase also works just before the rewrite phrase, if you don't pause between them.
- **Different instructions per app** (new Apps tab, Windows), picked by the window title.
- **Search** in the History window.

## History, paste last, and your own terms

- **History:** the tray menu's **History…** shows the last 7 days of what you dictated, and of the text you ran through Cleanup or Rewrite, before and after. Copy an entry, or run it through the review window again. Only words are kept, never audio, and only on your computer. Turn it off, or find its hotkey, on the History tab of Settings.
- **Paste last:** press **Ctrl+Alt+V** to paste the newest entry again (change the key on the History tab of Settings). The tray menu's **Copy last** puts it on the clipboard.
- **Names and terms:** the new **Terms** tab of Settings lists them and how each often comes out wrong. Add, edit or remove them there, or import a CSV file with the term in the first column and the wrong spellings in the next ones. Those are corrected in every dictation mode, Raw included, and Cleanup and Rewrite are told your spellings.
- **The log is kept for 7 days** (change that on the History tab of Settings). It includes the words you dictate. **The first start of this version deletes older log lines.**
- **Settings is tidier:** a new History tab, shorter explanations, the AI setup steps behind a **How to set up** button, and the Claude token next to the Claude model.
- On Linux, KDE may ask once more to allow the shortcuts, because there is a new one.

## Your first words aren't cut off any more (Windows)

- LucidType now keeps the microphone open between recordings and holds the last half second in memory, so a recording starts with what you said just before you pressed the key. That audio is thrown away unless you press.
- Windows shows the microphone as in use while LucidType runs, and may not go to sleep on its own. The mic closes while the PC is locked. To turn this off, untick **Keep the microphone open** on the Audio tab of Settings.

## Other dictation changes

- Recording continues for a moment after you stop, so the last word isn't clipped.
- A space is added after everything dictation pastes, so your next sentence doesn't run into it.
- Cleanup's standard prompt now adds question marks to questions worded as statements, spells out "'cause", "gotta", "gonna", "wanna" and "kinda", and fixes misheard words that make no sense where they stand ("had hawk" becomes "ad hoc"). **If you have edited your Cleanup prompt, it is left as you wrote it**; add the rules yourself if you want them. Raw mode doesn't use the AI, so it types what the speech server heard.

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
