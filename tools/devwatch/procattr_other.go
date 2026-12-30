//go:build !linux

package main

import (
	"os/exec"
	"syscall"
)

// setProcAttr mengatur atribut proses anak pada sistem non-Linux. Setpgid tetap
// dipakai agar Ctrl+C tidak langsung mematikan server; devwatch yang menghentikan
// server secara rapi.
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
