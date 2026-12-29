package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func hide(*exec.Cmd)             {}
func decoder(base string) string { return filepath.Join(base, "decoder", "linux", "vgmstream-cli") }
func freeSpace(d string) (int64, error) {
	var s syscall.Statfs_t
	err := syscall.Statfs(d, &s)
	return int64(s.Bavail) * int64(s.Bsize), err
}
func steamRoots() []string {
	h, _ := os.UserHomeDir()
	return []string{filepath.Join(h, ".steam", "steam"), filepath.Join(h, ".local", "share", "Steam"), filepath.Join(h, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam"), filepath.Join(h, "snap", "steam", "common", ".local", "share", "Steam")}
}

func main() { cli() }
