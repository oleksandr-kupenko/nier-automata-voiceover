package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// cli is the text version: the only one on Linux, and on Windows the one for scripts and agents (-do).
func cli() {
	dir := flag.String("game", "", T("папка NieRAutomata"))
	act := flag.String("do", "", T("install або remove (без запитань)"))
	flag.Parse()
	in := bufio.NewReader(os.Stdin)
	ask := func(q string) string {
		fmt.Print(q)
		s, err := in.ReadString('\n')
		if err != nil && s == "" {
			os.Exit(1)
		}
		return strings.Trim(strings.TrimSpace(s), `'"`)
	}
	fmt.Println(T("NieR:Automata, українська озвучка (голоси створено ШІ)"))
	if *dir == "" {
		*dir = findGame()
	}
	for *act == "" && !(Game{*dir}).ok() {
		*dir = ask(T("Гру не знайдено. Вкажіть шлях до папки NieRAutomata: "))
	}
	g := Game{*dir}
	if !g.ok() {
		fmt.Println(T("У цій папці немає NieR:Automata:"), *dir)
		os.Exit(1)
	}
	fmt.Println(T("Гра:"), *dir)
	if *act == "" {
		if s := g.state(); s != nil && s.Phase == "installed" {
			if s.Lang == lang {
				fmt.Println(T("Українську озвучку вже встановлено."))
			} else {
				fmt.Println(T("Зараз встановлено російську озвучку. «Встановити» замінить її."))
			}
		}
		switch ask(T("1 - встановити, 2 - видалити, Enter - вийти: ")) {
		case "1":
			*act = "install"
		case "2":
			*act = "remove"
		default:
			return
		}
	}
	var stopped atomic.Bool
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() { <-c; stopped.Store(true); fmt.Println(T("\nЗупиняю...")) }()
	t, last := time.Now(), ""
	tty := false
	if i, err := os.Stdout.Stat(); err == nil {
		tty = i.Mode()&os.ModeCharDevice != 0
	}
	show := func(n int, s string) {
		if !tty { // a log file or a pipe: one line per stage
			if s != last {
				last = s
				fmt.Println(s)
			}
			return
		}
		if l := fmt.Sprintf("%3d%%  %s", n, s); l != last {
			last = l
			fmt.Printf("\r\033[K%s", l)
		}
	}
	var err error
	switch *act {
	case "install":
		err = g.install(baseDir(), stopped.Load, show)
	case "remove":
		if !g.used() {
			fmt.Println(T("Українську озвучку не встановлено, видаляти нічого."))
			return
		}
		err = g.remove(show)
	default:
		fmt.Println(T("Невідома дія:"), *act)
		os.Exit(2)
	}
	fmt.Println()
	if err != nil {
		fmt.Println(T("Помилка:"), err)
		os.Exit(1)
	}
	fmt.Println(T("Час:"), since(t))
}
