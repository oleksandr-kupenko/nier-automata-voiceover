# NieR:Automata voice-over: Ukrainian and Russian

AI voice-over for the PC (Steam) version of NieR:Automata. The new voices play **over the original English ones**, which stay quietly audible, so you still hear how the actors performed the scene.

| Language | Instructions | Download |
|---|---|---|
| Ukrainian / Українська | [ukrainian/README.md](ukrainian/README.md) | [NieR_UA_Voice.zip](https://github.com/oleksandr-kupenko/nier-automata-voiceover/releases/latest/download/NieR_UA_Voice.zip) |
| Russian / Русский | [russian/README.md](russian/README.md) | [NieR_RU_Voice.zip](https://github.com/oleksandr-kupenko/nier-automata-voiceover/releases/latest/download/NieR_RU_Voice.zip) |

**Listen first** (about 26 seconds each):

| | 2B and 9S | A2 and Pod 042 |
|---|---|---|
| Ukrainian | [play](https://github.com/oleksandr-kupenko/nier-automata-voiceover/raw/main/samples/uk-2b-9s.mp3) | [play](https://github.com/oleksandr-kupenko/nier-automata-voiceover/raw/main/samples/uk-a2-pod042.mp3) |
| Russian | [play](https://github.com/oleksandr-kupenko/nier-automata-voiceover/raw/main/samples/ru-2b-9s.mp3) | [play](https://github.com/oleksandr-kupenko/nier-automata-voiceover/raw/main/samples/ru-a2-pod042.mp3) |

## Contents

- [What it does](#what-it-does)
- [Install](#install)
- [Install with an AI agent](#install-with-an-ai-agent)
- [Uninstall](#uninstall)
- [Requirements](#requirements)
- [How it works](#how-it-works)
- [Repository layout](#repository-layout)
- [Build it yourself](#build-it-yourself)
- [Voice quality](#voice-quality)
- [Status and known limits](#status-and-known-limits)
- [Report a mistake](#report-a-mistake)
- [Credits and terms](#credits-and-terms)

## What it does

- Voices the in-game dialogue and 126 cutscenes, including the trailer before the main menu.
- Gives different characters different voices.
- Leaves subtitles and menus alone.

## Install

1. Close the game. Download the archive for your language and unpack all of it.
2. **Windows:** run `NieR_UA_Voice.exe` or `NieR_RU_Voice.exe` and press the install button.
   **Linux / Steam Deck:** run `install-linux.sh` in desktop mode and choose `1`.
3. In the game settings, set the voice language to English.

The installer looks for the Steam copy of the game by itself. If it does not find it, point it to the `NieRAutomata` folder.

The program is not digitally signed, so Windows SmartScreen may show a warning. Its source code is in [installer](installer), and each release lists SHA-256 checksums.

## Install with an AI agent

If you have Claude Code or Codex (ChatGPT) on your PC, give it the link to this repository, name the language and say where the game is. It does the rest by following [AGENTS.md](AGENTS.md). For example:

> Install the Ukrainian voice-over from https://github.com/oleksandr-kupenko/nier-automata-voiceover. The game is in D:\SteamLibrary\steamapps\common\NieRAutomata

## Uninstall

Run the same program and press the remove button (`2` on Linux). Your original files are put back. Until then, keep the `voice-dub` folder inside the game folder: it holds those originals.

## Requirements

- NieR:Automata on Steam with unmodified sound files
- Windows 10/11 (64-bit), Linux or Steam Deck
- About 5.5 GB of free space on the drive with the game

## How it works

The downloads contain **no game files**: only the synthesized speech and the numbers needed for mixing. The installer

1. checks that your sound files are the original ones;
2. decodes the lines it needs from your own copy of the game;
3. lowers the original voice by 11 dB while the new one speaks and mixes them;
4. writes new sound archives and updates the game's index files;
5. checks the result, and only then swaps the files, keeping the originals.

If anything fails or you cancel, the game stays as it was.

## Repository layout

| Folder | Contents |
|---|---|
| [ukrainian](ukrainian) | Ukrainian speech package and instructions |
| [russian](russian) | Russian speech package and instructions |
| [installer](installer) | Installer source code (Go, no dependencies) |
| [samples](samples) | Short examples of the finished mix, with the original voices underneath |
| [AGENTS.md](AGENTS.md) | Installation steps for AI agents |
| [decoder](decoder) | [vgmstream](https://github.com/vgmstream/vgmstream) builds used to read the game's audio |

## Build it yourself

You need Go 1.27 or newer and Python 3.

```bash
python3 build.py
```

The archives appear in `dist`.

## Voice quality

The voices come from simple models that run on a home PC, so do not expect studio acting.

Much livelier voices are within reach with models like Gemini. The script is about 3.5 hours of speech, or roughly 300 thousand audio tokens. At the price of Gemini 3.8 Flash TTS from January 1, 2027 ($18 per million audio tokens) one full pass costs about $6; retakes add to that. With voices picked or created to fit each character, the result can come close to professional voice actors.

## Status and known limits

- This is an early version. The game has not been played through with it: only the beginning was checked in the game itself, with an earlier Russian build. The Ukrainian version has been checked on sound files only.
- Installing and removing were tested on Linux and through Wine on a copy of the game's sound files. Reports from real Windows PCs and Steam Decks are welcome in [Issues](https://github.com/oleksandr-kupenko/nier-automata-voiceover/issues).
- Translation and voices are machine-made. Expect some wrong stresses and awkward lines.
- Subtitles from other translations will not match the spoken lines word for word.
- Only one language can be installed at a time. Installing the other one replaces it.

## Report a mistake

Please report bad mistakes in the dialogue in [Issues](https://github.com/oleksandr-kupenko/nier-automata-voiceover/issues): the language, the scene or the subtitle, and what is wrong. You can also attach your own re-voiced lines, packed in a zip archive.

## Credits and terms

- Ukrainian speech: [HolosTTS](https://huggingface.co/patriotyk/HolosTTS) by patriotyk, with ukrainian-word-stress and ipa-uk
- Russian speech: [Silero Models](https://github.com/snakers4/silero-models), CC BY-NC-SA 4.0
- Audio decoding: [vgmstream](https://github.com/vgmstream/vgmstream), see [COPYING](decoder/windows/COPYING)

This is a free, unofficial fan project, not affiliated with Square Enix or PlatinumGames. NieR:Automata belongs to its owners. The voice packages are for non-commercial use only: please do not sell them. If you hold rights to something here and object to its use, open an issue.
