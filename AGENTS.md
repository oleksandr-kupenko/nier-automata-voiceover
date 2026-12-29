# Instructions for AI agents (Claude Code, Codex and others)

The user wants the NieR:Automata voice-over installed on this computer. Use the released archive; you do not need to build anything.

1. Find out which language they want: Ukrainian (`NieR_UA_Voice`) or Russian (`NieR_RU_Voice`). Only one can be installed at a time.
2. Find the game folder `NieRAutomata` (it contains `NieRAutomata.exe` and `data/sound`). The user may have told you where it is. The installer also looks through the Steam libraries by itself when `-game` is left out.
3. Make sure the game is closed. The drive with the game needs about 5.5 GB of free space.
4. Download the archive and `SHA256SUMS.txt` into a new folder outside the game, and compare the checksum:
   - `https://github.com/oleksandr-kupenko/nier-automata-voiceover/releases/latest/download/NieR_UA_Voice.zip`
   - `https://github.com/oleksandr-kupenko/nier-automata-voiceover/releases/latest/download/NieR_RU_Voice.zip`
   - `https://github.com/oleksandr-kupenko/nier-automata-voiceover/releases/latest/download/SHA256SUMS.txt`
5. Unpack all of it and run the installer without its window (replace `UA` with `RU` for Russian).

   Windows, PowerShell, from the unpacked folder:

   ```powershell
   $p = Start-Process .\NieR_UA_Voice.exe -ArgumentList '-do install -game "D:\SteamLibrary\steamapps\common\NieRAutomata"' -Wait -PassThru -RedirectStandardOutput install.log
   Get-Content install.log -Encoding UTF8; $p.ExitCode
   ```

   Linux / Steam Deck:

   ```bash
   bash install-linux.sh -do install -game "$HOME/.local/share/Steam/steamapps/common/NieRAutomata"
   ```

6. Exit code `0` means it is installed. It usually takes a few minutes, so do not stop it early. On any other code the message at the end says why, and the original files stay in place or are put back.
7. Tell the user to set the voice language to English in the game settings.

To uninstall, run the same command with `-do remove`.

Rules:

- Do not edit, move or delete the game's files yourself, and never delete the `voice-dub` folder inside the game folder: it holds the user's original files.
- If the installer says a sound file was changed, another voice mod is probably installed. Tell the user and let them decide. The fix is to remove that mod and then use Steam: Properties > Installed Files > Verify integrity of game files.
- Do not turn off antivirus or SmartScreen. If something blocks the program, tell the user.
