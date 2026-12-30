//go:build linux

package main

import (
	"os/exec"
	"syscall"
)

// setProcAttr mengatur atribut proses anak. Setpgid memisahkan server dari
// process group terminal agar Ctrl+C hanya sampai ke devwatch (devwatch sendiri
// yang menghentikan server secara rapi). Pdeathsig memastikan server ikut mati
// bila devwatch berhenti mendadak (mis. di-SIGKILL), sehingga tidak ada proses
// yang tertinggal dan menahan port.
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:   true,
		Pdeathsig: syscall.SIGTERM,
	}
}
