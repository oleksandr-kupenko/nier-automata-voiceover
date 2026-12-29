package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	user     = syscall.NewLazyDLL("user32.dll")
	gdi      = syscall.NewLazyDLL("gdi32.dll")
	kernel   = syscall.NewLazyDLL("kernel32.dll")
	shell    = syscall.NewLazyDLL("shell32.dll")
	comctl   = syscall.NewLazyDLL("comctl32.dll")
	ole      = syscall.NewLazyDLL("ole32.dll")
	sendMsg  = user.NewProc("SendMessageW")
	postMsg  = user.NewProc("PostMessageW")
	defProc  = user.NewProc("DefWindowProcW")
	create   = user.NewProc("CreateWindowExW")
	setText  = user.NewProc("SetWindowTextW")
	enable   = user.NewProc("EnableWindow")
	msgBox   = user.NewProc("MessageBoxW")
	getText  = user.NewProc("GetWindowTextW")
	destroy  = user.NewProc("DestroyWindow")
	quitMsg  = user.NewProc("PostQuitMessage")
	sysColor = user.NewProc("GetSysColorBrush")
)

func hide(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
func decoder(base string) string {
	return filepath.Join(base, "decoder", "windows", "vgmstream-cli.exe")
}
func utf(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}

// up keeps the last strings alive, so the collector cannot free one while Windows still reads it.
var alive struct {
	sync.Mutex
	p [512]*uint16
	n int
}

func up(s string) uintptr {
	alive.Lock()
	defer alive.Unlock()
	p := utf(s)
	alive.p[alive.n%len(alive.p)] = p
	alive.n++
	return uintptr(unsafe.Pointer(p))
}

var message [8]uintptr // global: a stack variable could move while Windows writes to it

func freeSpace(d string) (int64, error) {
	var n int64
	r, _, err := kernel.NewProc("GetDiskFreeSpaceExW").Call(up(d), uintptr(unsafe.Pointer(&n)), 0, 0)
	if r == 0 {
		return 0, err
	}
	return n, nil
}

func registry(root syscall.Handle, key, name string) string {
	var h syscall.Handle
	if syscall.RegOpenKeyEx(root, utf(key), 0, syscall.KEY_READ, &h) != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)
	b := make([]uint16, 1024)
	n, t := uint32(len(b)*2), uint32(0)
	if syscall.RegQueryValueEx(h, utf(name), nil, &t, (*byte)(unsafe.Pointer(&b[0])), &n) != nil {
		return ""
	}
	return filepath.FromSlash(syscall.UTF16ToString(b))
}
func steamRoots() (r []string) {
	for _, s := range []string{registry(syscall.HKEY_CURRENT_USER, `Software\Valve\Steam`, "SteamPath"), registry(syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"), `C:\Program Files (x86)\Steam`, `C:\Program Files\Steam`} {
		if s != "" {
			r = append(r, s)
		}
	}
	return
}

const (
	idPath = 100 + iota
	idBrowse
	idInstall
	idRemove
	idBar
	idStatus
	wmProgress = 0x8001
	wmDone     = 0x8002
)

type ui struct {
	wnd     uintptr
	c       map[int]uintptr
	busy    bool
	closing bool
	stop    atomic.Bool
	percent atomic.Int32
	text    atomic.Value
	err     error
	scale   func(int) uintptr
}

// extra is a hook for test builds.
var extra func(w, m uintptr)

var app = &ui{c: map[int]uintptr{}}

func (u *ui) send(id int, msg, w, l uintptr) uintptr {
	r, _, _ := sendMsg.Call(u.c[id], msg, w, l)
	return r
}
func (u *ui) status(s string) { setText.Call(u.c[idStatus], up(s)) }
func (u *ui) path() string {
	b := make([]uint16, 2048)
	getText.Call(u.c[idPath], uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return strings.Trim(strings.TrimSpace(syscall.UTF16ToString(b)), `"`)
}
func (u *ui) box(s string, flags uintptr) uintptr {
	r, _, _ := msgBox.Call(u.wnd, up(s), up(T("NieR:Automata, українська озвучка")), flags)
	return r
}
func (u *ui) lock(on bool) {
	u.busy = on
	for _, i := range []int{idPath, idBrowse, idRemove} {
		v := uintptr(1)
		if on {
			v = 0
		}
		enable.Call(u.c[i], v)
	}
	t := T("Встановити")
	if on {
		t = T("Скасувати")
	}
	setText.Call(u.c[idInstall], up(t))
	enable.Call(u.c[idInstall], 1)
}
func (u *ui) refresh() {
	g := Game{u.path()}
	switch s := g.state(); {
	case u.path() == "" || !g.ok():
		u.status(T("Гру не знайдено. Натисніть «Огляд» і вкажіть папку NieRAutomata."))
	case s != nil && s.Phase == "installed" && s.Lang != lang:
		u.status(T("Зараз встановлено російську озвучку. «Встановити» замінить її."))
	case s != nil && s.Phase == "installed":
		u.status(T("Українську озвучку встановлено."))
	case s != nil:
		u.status(T("Минуле встановлення перервано. Натисніть «Видалити», щоб повернути оригінал."))
	default:
		u.status(T("Гру знайдено. Перед встановленням закрийте її."))
	}
}
func (u *ui) run(f func(Progress) error) {
	u.stop.Store(false)
	u.lock(true)
	go func() {
		u.err = f(func(n int, s string) {
			u.percent.Store(int32(n))
			u.text.Store(s)
			postMsg.Call(u.wnd, wmProgress, 0, 0)
		})
		postMsg.Call(u.wnd, wmDone, 0, 0)
	}()
}
func (u *ui) browse() {
	b := make([]uint16, 2048)
	bi := struct {
		owner, root uintptr
		name        *uint16
		title       *uint16
		flags       uint32
		fn, lp      uintptr
		image       int32
	}{owner: u.wnd, name: &b[0], title: utf(T("Вкажіть папку NieRAutomata (там, де лежить NieRAutomata.exe)")), flags: 0x51}
	l, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&bi)))
	if l == 0 {
		return
	}
	shell.NewProc("SHGetPathFromIDListW").Call(l, uintptr(unsafe.Pointer(&b[0])))
	ole.NewProc("CoTaskMemFree").Call(l)
	setText.Call(u.c[idPath], uintptr(unsafe.Pointer(&b[0])))
	u.refresh()
}

func (u *ui) command(id int) {
	g := Game{u.path()}
	switch id {
	case idBrowse:
		u.browse()
	case idInstall:
		if u.busy {
			u.stop.Store(true)
			enable.Call(u.c[idInstall], 0)
			u.status(T("Зупиняю..."))
			return
		}
		if !g.ok() {
			u.box(T("У цій папці немає NieR:Automata. Вкажіть папку NieRAutomata, де лежить NieRAutomata.exe."), 0x30)
			return
		}
		u.run(func(p Progress) error { return g.install(baseDir(), u.stop.Load, p) })
	case idRemove:
		if !g.used() {
			u.box(T("Українську озвучку тут не встановлено, видаляти нічого."), 0x40)
			return
		}
		u.run(g.remove)
		enable.Call(u.c[idInstall], 0)
	}
}

func proc(w, m, a, b uintptr) uintptr {
	u := app
	if extra != nil {
		extra(w, m)
	}
	switch m {
	case 0x0111: // WM_COMMAND
		if a>>16 == 0 {
			u.command(int(a & 0xffff))
		} else if a&0xffff == idPath && a>>16 == 0x300 && u.wnd != 0 && !u.busy { // EN_CHANGE
			u.refresh()
		}
		return 0
	case 0x0138: // WM_CTLCOLORSTATIC
		r, _, _ := sysColor.Call(15)
		gdi.NewProc("SetBkMode").Call(a, 1)
		return r
	case wmProgress:
		if s, ok := u.text.Load().(string); ok && u.busy && !u.stop.Load() {
			n := int(u.percent.Load())
			u.send(idBar, 0x402, uintptr(n), 0)
			u.status(fmt.Sprintf("%s %d%%", s, n))
		}
		return 0
	case wmDone:
		u.lock(false)
		u.send(idBar, 0x402, 0, 0)
		if u.closing {
			destroy.Call(w)
			return 0
		}
		if u.err != nil {
			u.refresh()
			flag := uintptr(0x10)
			if u.err == errStopped {
				flag = 0x40
			}
			u.box(u.err.Error(), flag)
			return 0
		}
		if s, ok := u.text.Load().(string); ok {
			u.refresh()
			u.box(s, 0x40)
		}
		return 0
	case 0x0010: // WM_CLOSE
		if u.busy { // stop first, close when the files are in a clean state
			u.stop.Store(true)
			u.closing = true
			u.status(T("Зупиняю..."))
			return 0
		}
		destroy.Call(w)
		return 0
	case 0x0002: // WM_DESTROY
		quitMsg.Call(0)
		return 0
	}
	r, _, _ := defProc.Call(w, m, a, b)
	return r
}

// modernLook turns on the current control style; without it the window still works, only looks older.
func modernLook() {
	f, err := os.CreateTemp("", "nierua*.manifest")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	f.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0"><dependency><dependentAssembly><assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="amd64" publicKeyToken="6595b64144ccf1df" language="*"/></dependentAssembly></dependency></assembly>`)
	f.Close()
	c := struct {
		size, flags uint32
		source      *uint16
		arch, lang  uint16
		dir, res    uintptr
		app         uintptr
		module      uintptr
	}{source: utf(f.Name())}
	c.size = uint32(unsafe.Sizeof(c))
	h, _, _ := kernel.NewProc("CreateActCtxW").Call(uintptr(unsafe.Pointer(&c)))
	if h != ^uintptr(0) {
		var k uintptr
		kernel.NewProc("ActivateActCtx").Call(h, uintptr(unsafe.Pointer(&k)))
	}
}

// silent tells whether the program was started with -do install or -do remove, without the window.
func silent() bool {
	for _, a := range os.Args[1:] {
		if a = strings.TrimLeft(a, "-"); a == "do" || strings.HasPrefix(a, "do=") {
			return true
		}
	}
	return false
}

func main() {
	if silent() {
		cli()
		return
	}
	runtime.LockOSThread()
	u := app
	user.NewProc("SetProcessDPIAware").Call()
	ole.NewProc("CoInitialize").Call(0)
	modernLook()
	icc := [2]uint32{8, 0x20 | 0x4000}
	comctl.NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&icc[0])))
	dc, _, _ := user.NewProc("GetDC").Call(0)
	dpi, _, _ := gdi.NewProc("GetDeviceCaps").Call(dc, 88)
	user.NewProc("ReleaseDC").Call(0, dc)
	if dpi < 96 {
		dpi = 96
	}
	s := func(n int) uintptr { return uintptr(n * int(dpi) / 96) }
	inst, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	icon, _, _ := user.NewProc("LoadIconW").Call(0, 32512)
	bg, _, _ := sysColor.Call(15)
	wc := struct {
		size, style        uint32
		proc               uintptr
		extra, wndExtra    int32
		inst, icon, cursor uintptr
		bg                 uintptr
		menu, class        *uint16
		small              uintptr
	}{proc: syscall.NewCallback(proc), inst: inst, icon: icon, cursor: cursor, bg: bg, class: utf("NierVoice")}
	wc.size = uint32(unsafe.Sizeof(wc))
	user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	const style = 0x00CA0000 // caption, system menu, minimise
	rc := [4]int32{0, 0, int32(s(560)), int32(s(272))}
	user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&rc[0])), style, 0)
	w, h := uintptr(rc[2]-rc[0]), uintptr(rc[3]-rc[1])
	sw, _, _ := user.NewProc("GetSystemMetrics").Call(0)
	sh, _, _ := user.NewProc("GetSystemMetrics").Call(1)
	wnd, _, _ := create.Call(0, up("NierVoice"), up(T("NieR:Automata, українська озвучка")), style, (sw-w)/2, (sh-h)/2, w, h, 0, 0, inst, 0)
	font := func(px, weight int) uintptr {
		f, _, _ := gdi.NewProc("CreateFontW").Call(^(s(px) - 1), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, up("Segoe UI"))
		return f
	}
	normal, big := font(15, 400), font(21, 600)
	add := func(id int, class, text string, st uintptr, x, y, cw, ch int) uintptr {
		ex := uintptr(0)
		if class == "EDIT" {
			ex = 0x200
		}
		c, _, _ := create.Call(ex, up(class), up(text), 0x50000000|st, s(x), s(y), s(cw), s(ch), wnd, uintptr(id), inst, 0)
		sendMsg.Call(c, 0x30, normal, 1)
		u.c[id] = c
		return c
	}
	t := add(1, "STATIC", T("Українська озвучка NieR:Automata"), 0, 20, 14, 520, 30)
	sendMsg.Call(t, 0x30, big, 1)
	add(2, "STATIC", T("Голоси створено штучним інтелектом. Озвучка безкоштовна."), 0, 20, 46, 520, 22)
	add(3, "STATIC", T("Папка гри:"), 0, 20, 80, 520, 20)
	add(idPath, "EDIT", "", 0x10080, 20, 102, 410, 26)
	add(idBrowse, "BUTTON", T("Огляд..."), 0x10000, 440, 101, 100, 28)
	add(idBar, "msctls_progress32", "", 0, 20, 146, 520, 18)
	add(idStatus, "STATIC", "", 0, 20, 172, 520, 40)
	add(idInstall, "BUTTON", T("Встановити"), 0x30001, 290, 224, 120, 32)
	add(idRemove, "BUTTON", T("Видалити"), 0x10000, 420, 224, 120, 32)
	u.wnd = wnd
	setText.Call(u.c[idPath], up(findGame()))
	u.refresh()
	user.NewProc("ShowWindow").Call(wnd, 1)
	user.NewProc("UpdateWindow").Call(wnd)
	mp := uintptr(unsafe.Pointer(&message[0]))
	get, dlg, tr, dis := user.NewProc("GetMessageW"), user.NewProc("IsDialogMessageW"), user.NewProc("TranslateMessage"), user.NewProc("DispatchMessageW")
	for {
		if r, _, _ := get.Call(mp, 0, 0, 0); int32(r) <= 0 {
			return
		}
		if r, _, _ := dlg.Call(wnd, mp); r == 0 {
			tr.Call(mp)
			dis.Call(mp)
		}
	}
}
