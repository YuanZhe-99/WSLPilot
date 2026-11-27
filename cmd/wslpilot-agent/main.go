// Command wslpilot-agent does WSLPilot's work while the window is closed.
// It runs as the signed-in user, never elevated.
//
//	wslpilot-agent run-due     run backup plans that are due, then exit
//	                           (started every 15 minutes by Task Scheduler)
//	wslpilot-agent watch       restart containers by their restart policy,
//	                           start Compose projects marked autostart, and
//	                           run due plans every 5 minutes (started at sign-in)
//	wslpilot-agent install     register the task and the sign-in entry
//	wslpilot-agent uninstall   remove them
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"time"

	"github.com/YuanZhe-99/WSLPilot/internal/core"
	"github.com/YuanZhe-99/WSLPilot/internal/restart"
	"github.com/YuanZhe-99/WSLPilot/internal/scheduler"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: wslpilot-agent run-due | watch | install | uninstall")
		os.Exit(2)
	}
	k, err := core.New()
	if err != nil {
		log.Fatal(err)
	}
	setupLog(k.Store.Path("logs/agent.log"))
	native, _ := k.WSLc.HasNativeCompose(context.Background())
	k.WireCompose(native)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch os.Args[1] {
	case "run-due":
		err = k.Scheduler.RunDue(ctx)
		if errors.Is(err, scheduler.ErrBusy) {
			err = nil // the GUI or another agent is on it
		}
	case "watch":
		err = watch(ctx, k)
	case "install":
		err = scheduler.Install(ctx, core.AgentPath())
	case "uninstall":
		err = scheduler.Uninstall(ctx)
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("%s: %v", os.Args[1], err)
		os.Exit(1)
	}
}

// watch runs the restart watcher, Compose autostart and periodic plans.
func watch(ctx context.Context, k *core.Core) error {
	if k.AutostartCompose != nil {
		go k.AutostartCompose(ctx, func(s string) { log.Print(s) })
	}
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			if err := k.Scheduler.RunDue(ctx); err != nil && !errors.Is(err, scheduler.ErrBusy) {
				log.Printf("run-due: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	w := &restart.Watcher{E: k.WSLc, Log: func(s string) { log.Print(s) }}
	return w.Run(ctx)
}

const agentLogMax = 2 << 20 // 2 MiB hard cap on agent.log

// setupLog sends standard logs to path, bounded in place to agentLogMax.
func setupLog(path string) {
	if lw, err := openBoundedLog(path, agentLogMax); err == nil {
		log.SetOutput(lw)
	}
}

// boundedLog writes lines to path and trims oldest lines in place when the file
// exceeds max bytes (removing any legacy ".1" backup).
type boundedLog struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

func openBoundedLog(path string, maxBytes int64) (*boundedLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	_ = os.Remove(path + ".1")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	w := &boundedLog{path: path, max: maxBytes, f: f, size: info.Size()}
	if maxBytes > 0 && w.size > maxBytes {
		_ = w.trimFor(0)
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		_ = f.Close()
		return nil, err
	}
	return w, nil
}

func (w *boundedLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.max > 0 && int64(len(p)) >= w.max {
		if err := w.rewrite(p[int64(len(p))-w.max:]); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	if w.max > 0 && w.size+int64(len(p)) > w.max {
		if err := w.trimFor(int64(len(p))); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *boundedLog) trimFor(incoming int64) error {
	target := min(w.max/2, w.max-incoming)
	if target <= 0 {
		return w.rewrite(nil)
	}
	start := max(w.size-target, 0)
	if _, err := w.f.Seek(start, io.SeekStart); err != nil {
		return err
	}
	tail, err := io.ReadAll(w.f)
	if err != nil {
		return err
	}
	if start > 0 {
		if i := bytes.IndexByte(tail, '\n'); i >= 0 {
			tail = tail[i+1:]
		} else {
			tail = nil
		}
	}
	return w.rewrite(tail)
}

func (w *boundedLog) rewrite(data []byte) error {
	if _, err := w.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := w.f.Truncate(0); err != nil {
		return err
	}
	n, err := w.f.Write(data)
	w.size = int64(n)
	return err
}

func (w *boundedLog) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}
