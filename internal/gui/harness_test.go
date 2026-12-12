package gui

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/capability"
	"github.com/YuanZhe-99/WSLPilot/internal/core"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/procexec"
	"github.com/YuanZhe-99/WSLPilot/internal/scheduler"
	"github.com/YuanZhe-99/WSLPilot/internal/store"
	"github.com/YuanZhe-99/WSLPilot/internal/volume"
	"github.com/YuanZhe-99/WSLPilot/internal/wsl"
	"github.com/YuanZhe-99/WSLPilot/internal/wslc"
)

// fakeHost records what the GUI asks of the system.
type fakeHost struct {
	mu        sync.Mutex
	terminals [][]string
	ops       []WindowOp
	language  string
}

func (h *fakeHost) PickFiles(string, bool, ...string) []string      { return nil }
func (h *fakeHost) PickSave(string, string) string                  { return "" }
func (h *fakeHost) OpenPath(string)                                 {}
func (h *fakeHost) OpenURL(string)                                  {}
func (h *fakeHost) Notify(string, string)                           {}
func (h *fakeHost) SetOpenAtLogin(bool) error                       { return nil }
func (h *fakeHost) OpenAtLogin() bool                               { return false }
func (h *fakeHost) SetTheme(string)                                 {}
func (h *fakeHost) SetLanguage(tag string)                          { h.language = tag }
func (h *fakeHost) Window(op WindowOp)                              { h.mu.Lock(); h.ops = append(h.ops, op); h.mu.Unlock() }
func (h *fakeHost) Maximized() bool                                 { return false }
func (h *fakeHost) UpdatesEnabled() bool                            { return false }
func (h *fakeHost) CheckUpdate(context.Context) (*AppUpdate, error) { return nil, nil }
func (h *fakeHost) Relaunch()                                       {}
func (h *fakeHost) IdleSeconds() float64                            { return 0 }
func (h *fakeHost) Terminal(title string, argv []string) (Term, error) {
	h.mu.Lock()
	h.terminals = append(h.terminals, argv)
	h.mu.Unlock()
	return fakeTerm{}, nil
}

// fakeTerm stands in for a terminal session.
type fakeTerm struct{}

func (fakeTerm) View() ui.Element { return ui.Text("terminal") }
func (fakeTerm) Done() bool       { return false }
func (fakeTerm) Close()           {}

// fakeCmd answers commands by their argument line.
type fakeCmd struct {
	mu   sync.Mutex
	out  map[string]string
	runs []string
}

func (f *fakeCmd) run(ctx context.Context, name string, args ...string) (string, error) {
	key := strings.Join(args, " ")
	f.mu.Lock()
	f.runs = append(f.runs, name+" "+key)
	out, ok := f.out[key]
	f.mu.Unlock()
	if !ok {
		return "", &procexec.ExitError{Name: name, Args: args, Code: 1}
	}
	return out, nil
}

func (f *fakeCmd) stream(ctx context.Context, sp procexec.Spec) error {
	out, err := f.run(ctx, sp.Name, sp.Args...)
	if sp.Stdout != nil {
		io.WriteString(sp.Stdout, out)
	}
	return err
}

// ran reports whether a command line containing sub ran.
func (f *fakeCmd) ran(sub string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.runs {
		if strings.Contains(r, sub) {
			return true
		}
	}
	return false
}

// fixture reads an adapter fixture captured from a real run.
func fixture(t *testing.T, path string) string {
	b, err := os.ReadFile("../" + path)
	if err != nil {
		t.Fatal(err)
	}
	return procexec.Decode(b)
}

// testApp builds an App over fakes whose updates run on the test
// goroutine (drain), as Window.Update runs them on the UI thread.
func testApp(t *testing.T) (*App, *fakeCmd, *fakeHost) {
	cmd := &fakeCmd{out: map[string]string{
		"--list --verbose":         fixture(t, "wsl/testdata/3.0.3.0/list-verbose-utf16.txt"),
		"--list --running --quiet": "Debian\n",
		"--help":                   "--manage --compact",
		"container list --all --no-trunc --format json":      fixture(t, "wslc/testdata/3.0.3.0/containers.jsonl"),
		"image list --no-trunc --format json":                fixture(t, "wslc/testdata/3.0.3.0/images.jsonl"),
		"stats --no-trunc --format json":                     fixture(t, "wslc/testdata/3.0.3.0/stats.jsonl"),
		"volume list --quiet":                                "wslpilot-test-vol\nwslpilot-test-vhd\n",
		"volume inspect wslpilot-test-vol wslpilot-test-vhd": fixture(t, "wslc/testdata/3.0.3.0/v-inspect.json"),
		"network list --quiet --no-trunc":                    "",
		"--terminate Debian":                                 "",
		"--manage Debian --compact":                          "",
	}}
	cmd.out["container inspect bd5a5bc23b669c7023f4488cda09caa68cb4c14791e40da43eeaf10ff7e82652"] = fixture(t, "wslc/testdata/3.0.3.0/c-inspect.json")
	w := &wsl.Client{Run: cmd.run, Stream: cmd.stream, ReadRegistry: func() []wsl.RegEntry { return nil }}
	c := &wslc.Client{Run: cmd.run, Stream: cmd.stream}
	st := &store.Store{Dir: t.TempDir()}
	k := &core.Core{WSL: w, WSLc: c, Store: st, Jobs: &jobs.Manager{AuditPath: st.Path("audit.jsonl")},
		Volumes: &volume.Pipeline{E: c}, Prober: &capability.Prober{WSL: w, WSLc: c}}
	k.Backup = &backup.Runner{WSL: w, WSLc: c, Vol: k.Volumes}
	k.Scheduler = &scheduler.Service{Store: st, Do: k.BackupTarget}
	k.WireCompose(false)
	// Each test app has its own backup folder, never the user's.
	if err := k.SavePrefs(core.Prefs{BackupDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	h := &fakeHost{}
	// The closure keeps this test's channel: work left over from an
	// earlier test must not read the variable while this one replaces it.
	ch := make(chan func(), 1024)
	pending = ch
	a := New(k, h, func(fn func()) { ch <- fn })
	// Background work writes into the store; it must end before the
	// store's temporary folder is removed (cleanups run last first).
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { a.bg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
	a.probe = func(context.Context) capability.Report {
		return capability.Report{WSL: wsl.Version{WSL: "3.0.3.0", Kernel: "6.18.54.1-1"}, Distros: []string{"Debian"}, WSLcErr: errors.New("not installed")}
	}
	return a, cmd, h
}

// withWSLc gives the app a probe report with WSL and WSL Containers.
func withWSLc(a *App) {
	r := capability.Report{At: time.Now(), WSL: wsl.Version{WSL: "3.0.3.0", Kernel: "6.18.54.1-1"}, Distros: []string{"Debian", "wslpilot-test-d1"}}
	r.WSLc.Client.Version = "3.0.3.0"
	a.report = &r
}

// pending holds UI updates from background work of the current test app.
var pending chan func()

// drain applies the queued updates.
func drain() {
	for {
		select {
		case fn := <-pending:
			fn()
		default:
			return
		}
	}
}

// settle draws frames until cond holds (background work applies inline).
func settle(t *testing.T, tt *ui.Tester, cond func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		drain()
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not reached; texts %q", tt.Texts())
}

// frames draws a few frames, applying background results between them.
func frames(tt *ui.Tester, n int) {
	for i := 0; i < n; i++ {
		drain()
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
}

// hasPart reports whether some shown text contains sub.
func hasPart(tt *ui.Tester, sub string) bool {
	for _, v := range tt.Texts() {
		if strings.Contains(v, sub) {
			return true
		}
	}
	return false
}
