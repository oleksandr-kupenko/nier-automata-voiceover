#!/usr/bin/env python3
"""Builds the installer for Windows and Linux and packs one archive per language into dist/."""
import hashlib, os, subprocess, zipfile

os.chdir(os.path.dirname(os.path.abspath(__file__)))
os.makedirs('dist', exist_ok=True)
LANGS = {'ukrainian': ('NieR_UA_Voice', 'Натисніть Enter, щоб закрити вікно.'),
         'russian': ('NieR_RU_Voice', 'Нажмите Enter, чтобы закрыть окно.')}
RUN = '''#!/bin/bash
# Linux / Steam Deck: opens a terminal when started by double click.
cd "$(dirname "$(readlink -f "$0")")" || exit 1
chmod +x nier-voice-linux decoder/linux/vgmstream-cli 2>/dev/null
if [ $# -eq 0 ] && [ ! -t 0 ] && [ -z "$NIERVOICE_TERM" ]; then
  export NIERVOICE_TERM=1
  for t in "konsole -e" "gnome-terminal --wait --" "ptyxis --" "xfce4-terminal -x" "xterm -e"; do
    command -v "${t%% *}" >/dev/null && exec $t "$PWD/install-linux.sh"
  done
fi
./nier-voice-linux "$@"; code=$?
[ -n "$NIERVOICE_TERM" ] && read -rp "@WAIT@"
exit $code
'''


def go(goos, out, flags):
    env = dict(os.environ, GOOS=goos, GOARCH='amd64', CGO_ENABLED='0')
    subprocess.run(['go', 'build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w' + flags, '-o', '../dist/' + out, '.'],
                   cwd='installer', env=env, check=True)


def tree(d):
    return [os.path.join(r, f) for r, _, fs in os.walk(d) for f in fs]


go('linux', 'nier-voice-linux', '')
go('windows', 'nier-voice.exe', ' -H=windowsgui')
read = lambda f: open(f, 'rb').read()
sums = []
for lang, (name, wait) in LANGS.items():
    if not os.path.exists(lang + '/data/voice.json'):
        continue
    files = {name + '.exe': read('dist/nier-voice.exe'), 'nier-voice-linux': read('dist/nier-voice-linux'),
             'install-linux.sh': RUN.replace('@WAIT@', wait).encode(), 'README.md': read(lang + '/README.md')}
    files.update({os.path.relpath(f, lang): read(f) for f in tree(lang + '/data')})
    files.update({f: read(f) for f in tree('decoder')})
    out = f'dist/{name}.zip'
    with zipfile.ZipFile(out, 'w') as z:
        for f, data in sorted(files.items()):
            i = zipfile.ZipInfo(f'{name}/{f}'.replace(os.sep, '/'), (2026, 12, 29, 12, 0, 0))
            i.create_system = 3
            run = f.endswith(('.sh', 'nier-voice-linux', 'vgmstream-cli'))
            i.external_attr = (0o100755 if run else 0o100644) << 16
            i.compress_type = zipfile.ZIP_STORED if f.endswith('.ogg') else zipfile.ZIP_DEFLATED
            z.writestr(i, data)
    sums.append(f'{hashlib.sha256(read(out)).hexdigest()}  {name}.zip\n')
    print(name, len(files), 'files', round(os.path.getsize(out) / 1e6, 1), 'MB')
open('dist/SHA256SUMS.txt', 'w').writelines(sums)
