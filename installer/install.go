package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Everything the installer keeps lives in <game>/voice-dub: backup/ with the original files and state.json.
// New files are built in voice-dub/new and only then renamed into place, so an interrupted build changes nothing.

var errStopped = errors.New(T("Скасовано. Гру не змінено."))

const keep = "voice-dub"

type State struct {
	Version  string            `json:"version"`
	Lang     string            `json:"lang"`
	Phase    string            `json:"phase"` // "swapping" or "installed"
	Replaced map[string]string `json:"replaced"`
	Added    map[string]int64  `json:"added"`
}

type Game struct{ dir string }

func (g Game) sound(f string) string {
	return filepath.Join(g.dir, "data", "sound", filepath.FromSlash(f))
}
func (g Game) own(p ...string) string {
	return filepath.Join(append([]string{g.dir, keep}, p...)...)
}
func (g Game) ok() bool {
	_, a := os.Stat(g.sound("WwiseStreamInfo.wai"))
	_, b := os.Stat(g.sound("stream/" + en))
	return a == nil && b == nil
}

func (g Game) state() *State {
	b, err := os.ReadFile(g.own("state.json"))
	s := new(State)
	if err != nil || json.Unmarshal(b, s) != nil {
		return nil
	}
	return s
}

// used tells whether there is anything of ours to remove, including leftovers of an interrupted build.
func (g Game) used() bool { return exists(g.own()) }

func (g Game) save(s *State) error {
	b, _ := json.MarshalIndent(s, "", " ")
	t := g.own("state.tmp")
	f, err := os.Create(t)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(t, g.own("state.json"))
}

func sum(f string) (string, error) {
	h := sha256.New()
	r, err := os.Open(f)
	if err != nil {
		return "", err
	}
	defer r.Close()
	_, err = io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), err
}
func exists(f string) bool { _, err := os.Lstat(f); return err == nil }
func keys[T any](m map[string]T) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}

var errBusy = errors.New(T("Не вдалося змінити файли гри. Закрийте гру та Steam і спробуйте ще раз."))

// remove puts the original files back. It is safe to run again after an interruption at any point.
func (g Game) remove(p Progress) error {
	s := g.state()
	if s == nil {
		os.RemoveAll(g.own("new"))
		os.RemoveAll(g.own("tmp"))
		os.Remove(g.own("state.tmp"))
		os.Remove(g.own())
		p(100, T("Тимчасові файли прибрано, гра не змінена."))
		return nil
	}
	p(0, T("Повертаю оригінальні файли..."))
	for _, f := range keys(s.Replaced) {
		old, cur := g.own("backup", filepath.FromSlash(f)), g.sound(f)
		if !exists(old) {
			continue // not swapped yet, or already restored
		}
		if exists(cur) {
			h, err := sum(cur)
			if err != nil {
				return err
			}
			if h != s.Replaced[f] { // Steam or the player has put another file here since: it wins
				if err := os.Remove(old); err != nil {
					return err
				}
				continue
			}
			if err := os.Remove(cur); err != nil {
				return fmt.Errorf("%w\n(%v)", errBusy, err)
			}
		}
		if err := os.Rename(old, cur); err != nil {
			return fmt.Errorf("%w\n(%v)", errBusy, err)
		}
	}
	for _, f := range keys(s.Added) {
		if i, err := os.Lstat(g.sound(f)); err == nil && i.Size() == s.Added[f] {
			if err := os.Remove(g.sound(f)); err != nil {
				return fmt.Errorf("%w\n(%v)", errBusy, err)
			}
		}
	}
	if err := os.Remove(g.own("state.json")); err != nil {
		return err
	}
	if err := os.RemoveAll(g.own()); err != nil {
		return err
	}
	p(100, T("Оригінальну озвучку повернуто."))
	return nil
}

func (g Game) install(base string, stop func() bool, p Progress) (err error) {
	if !g.ok() {
		return errors.New(T("У цій папці немає NieR:Automata. Вкажіть папку NieRAutomata, де лежить NieRAutomata.exe."))
	}
	pk, err := loadPack(filepath.Join(base, "data"))
	if err != nil {
		return fmt.Errorf(T("Не знайдено папку data поруч із програмою. Розпакуйте весь архів і запустіть програму звідти.\n(%v)"), err)
	}
	if g.state() != nil {
		if err = g.remove(p); err != nil {
			return err
		}
	}
	p(0, T("Перевіряю файли гри..."))
	for i, f := range keys(pk.Orig) {
		if stop() {
			return errStopped
		}
		h, err := sum(g.sound(f))
		if err != nil || h != pk.Orig[f] {
			return fmt.Errorf(T("Файл %s змінено або його немає.\n\nМожливо, вже встановлено іншу озвучку. Видаліть її, потім у Steam: Властивості > Встановлені файли > Перевірити цілісність файлів гри. Після цього запустіть встановлення знову."), f)
		}
		p(i*100/len(pk.Orig), T("Перевіряю файли гри..."))
	}
	for _, f := range pk.Added {
		if exists(g.sound(f)) {
			return fmt.Errorf(T("У грі вже є файл %s від іншої озвучки. Спершу видаліть ту озвучку."), f)
		}
	}
	if free, err := freeSpace(g.dir); err == nil && free < pk.Size+500<<20 {
		return fmt.Errorf(T("Замало місця на диску з грою: потрібно %.1f ГБ, вільно %.1f ГБ."), float64(pk.Size+500<<20)/1e9, float64(free)/1e9)
	}
	os.RemoveAll(g.own("new"))
	os.RemoveAll(g.own("tmp"))
	if err = os.MkdirAll(g.own("tmp"), 0o755); err != nil {
		return fmt.Errorf(T("Немає доступу до папки гри. Запустіть програму від імені адміністратора.\n(%v)"), err)
	}
	defer func() {
		os.RemoveAll(g.own("tmp"))
		os.RemoveAll(g.own("new"))
		os.Remove(g.own()) // only if empty
	}()
	b := &builder{in: g.sound(""), out: g.own("new"), tmp: g.own("tmp"), data: filepath.Join(base, "data"), vgm: decoder(base), pack: pk}
	files, err := b.build(stop, p)
	if err != nil {
		return err
	}
	p(100, T("Ставлю файли в гру..."))
	s := &State{Version: pk.Version, Lang: lang, Phase: "swapping", Replaced: map[string]string{}, Added: map[string]int64{}}
	for _, f := range files {
		n := filepath.Join(b.out, filepath.FromSlash(f))
		if exists(g.sound(f)) {
			if s.Replaced[f], err = sum(n); err != nil {
				return err
			}
		} else {
			i, err := os.Stat(n)
			if err != nil {
				return err
			}
			s.Added[f] = i.Size()
		}
	}
	if err = g.save(s); err != nil {
		return err
	}
	swap := func() error {
		for _, f := range files {
			n, cur, old := filepath.Join(b.out, filepath.FromSlash(f)), g.sound(f), g.own("backup", filepath.FromSlash(f))
			if _, ok := s.Replaced[f]; ok {
				if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
					return err
				}
				if err := os.Rename(cur, old); err != nil {
					return err
				}
			}
			if err := os.Rename(n, cur); err != nil {
				return err
			}
		}
		return nil
	}
	if err = swap(); err != nil {
		if e := g.remove(func(int, string) {}); e != nil {
			return fmt.Errorf(T("%w\n(%v)\n\nНатисніть «Видалити», щоб повернути оригінальні файли."), errBusy, e)
		}
		return fmt.Errorf(T("%w\nОригінальні файли повернуто.\n(%v)"), errBusy, err)
	}
	s.Phase = "installed"
	if err = g.save(s); err != nil {
		return err
	}
	p(100, T("Готово! Озвучку встановлено."))
	return nil
}

// findGame looks through every Steam library.
func findGame() string {
	seen := map[string]bool{}
	for _, r := range steamRoots() {
		libs := []string{r}
		b, _ := os.ReadFile(filepath.Join(r, "steamapps", "libraryfolders.vdf"))
		for _, l := range strings.Split(string(b), "\n") {
			q := strings.Split(l, `"`)
			if len(q) >= 5 && q[1] == "path" {
				libs = append(libs, strings.ReplaceAll(q[3], `\\`, `\`))
			}
		}
		for _, l := range libs {
			d := filepath.Join(l, "steamapps", "common", "NieRAutomata")
			if !seen[d] && (Game{d}).ok() {
				return d
			}
			seen[d] = true
		}
	}
	return ""
}

// baseDir is the folder with the program, data and decoder.
func baseDir() string {
	e, err := os.Executable()
	if err != nil {
		return "."
	}
	if r, err := filepath.EvalSymlinks(e); err == nil {
		e = r
	}
	return filepath.Dir(e)
}

func since(t time.Time) string { return time.Since(t).Round(time.Second).String() }
