// Command devwatch menjalankan server Kontenara dalam mode watch: setiap
// perubahan pada kode Go, template HTML, CSS, atau JS memicu build ulang dan
// restart otomatis, sehingga siklus pengembangan tidak perlu build manual.
//
// Pemakaian:
//
//	go run ./tools/devwatch                      # :8080
//	go run ./tools/devwatch -addr :9090          # port lain
//
// Alat ini hanya memakai pustaka standar (tanpa fsnotify) dan melakukan polling
// ringan, sehingga tidak menambah dependensi proyek.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// extWatched adalah ekstensi berkas yang memicu build ulang.
var extWatched = map[string]bool{
	".go": true, ".html": true, ".css": true, ".js": true, ".svg": true,
}

// dirIgnored adalah direktori yang tidak perlu dipantau.
var dirIgnored = map[string]bool{
	".git": true, "node_modules": true, "data": true, "uploads": true,
	"tmp": true, ".cache": true, ".devwatch": true,
}

// fileIgnored adalah berkas hasil build yang tidak boleh memicu restart.
var fileIgnored = map[string]bool{
	"kontenara": true, "devwatch": true, "app.css": false,
}

func main() {
	addr := flag.String("addr", ":8080", "alamat listen HTTP server")
	bin := flag.String("bin", filepath.Join(os.TempDir(), "kontenara-dev"), "lokasi biner hasil build")
	debounce := flag.Duration("debounce", 350*time.Millisecond, "jeda untuk menggabungkan perubahan beruntun")
	interval := flag.Duration("interval", 400*time.Millisecond, "interval pemindaian berkas")
	flag.Parse()

	w := &watcher{addr: *addr, bin: *bin, debounce: *debounce}
	if err := w.run(*interval); err != nil {
		fmt.Fprintf(os.Stderr, "devwatch: %v\n", err)
		os.Exit(1)
	}
}

type watcher struct {
	addr     string
	bin      string
	debounce time.Duration

	mu   sync.Mutex
	proc *exec.Cmd
	stop bool
}

func (w *watcher) run(interval time.Duration) error {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		w.mu.Lock()
		w.stop = true
		w.mu.Unlock()
		w.kill()
		os.Exit(0)
	}()

	root, err := os.Getwd()
	if err != nil {
		return err
	}
	fmt.Printf("devwatch: memantau %s\n", root)
	fmt.Printf("devwatch: server akan berjalan di http://localhost%s\n\n", w.addr)

	if err := w.build(root); err != nil {
		fmt.Fprintf(os.Stderr, "devwatch: build awal gagal: %v\n", err)
	}
	w.start()

	prev := w.snapshot(root)
	for {
		time.Sleep(interval)
		cur := w.snapshot(root)
		if !differs(prev, cur) {
			prev = cur
			continue
		}
		prev = cur
		time.Sleep(w.debounce)
		prev = w.snapshot(root)

		if err := w.build(root); err != nil {
			fmt.Fprintf(os.Stderr, "devwatch: build gagal, server lama dibiarkan berjalan\n\n")
			continue
		}
		w.start()
	}
}

func (w *watcher) snapshot(root string) map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path == root {
				return nil
			}
			if dirIgnored[name] || (strings.HasPrefix(name, ".") && name != ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if fileIgnored[name] || !extWatched[strings.ToLower(filepath.Ext(name))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out[path] = fmt.Sprintf("%d:%d", info.ModTime().UnixNano(), info.Size())
		return nil
	})
	return out
}

func differs(a, b map[string]string) bool {
	if len(a) != len(b) {
		return true
	}
	for k, v := range a {
		if b[k] != v {
			return true
		}
	}
	return false
}

func (w *watcher) build(root string) error {
	tmp := w.bin + ".new"
	cmd := exec.Command("go", "build", "-o", tmp, "./cmd/server")
	cmd.Dir = root
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	start := time.Now()
	if err := cmd.Run(); err != nil {
		return err
	}
	if err := os.Rename(tmp, w.bin); err != nil {
		return err
	}
	fmt.Printf("devwatch: build selesai dalam %s\n", time.Since(start).Round(time.Millisecond))
	return nil
}

func (w *watcher) start() {
	w.kill()
	w.mu.Lock()
	if w.stop {
		w.mu.Unlock()
		return
	}
	cmd := exec.Command(w.bin, "-addr", w.addr)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		w.mu.Unlock()
		fmt.Fprintf(os.Stderr, "devwatch: gagal menjalankan server: %v\n", err)
		return
	}
	w.proc = cmd
	w.mu.Unlock()

	fmt.Printf("devwatch: server berjalan (pid %d)\n\n", cmd.Process.Pid)
	go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
}

func (w *watcher) kill() {
	w.mu.Lock()
	cmd := w.proc
	w.proc = nil
	w.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)

	done := make(chan struct{})
	go func() {
		for i := 0; i < 40; i++ {
			if syscall.Kill(cmd.Process.Pid, 0) != nil {
				close(done)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		close(done)
	}()
	<-done

	if syscall.Kill(cmd.Process.Pid, 0) == nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
