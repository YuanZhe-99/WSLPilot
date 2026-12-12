package gui

import (
	"context"
	"errors"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/procexec"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// startJob runs fn as a job; Tasks and the dashboard's Activity show it.
// Inputs: refresh runs on the UI thread when the job ends (reload the
// page's data).
// Side effects: a toast when the job ends.
func (a *App) startJob(title string, fn jobs.Func, refresh func()) {
	j := a.k.Jobs.Start(title, fn)
	go func() {
		st := j.Wait()
		a.update(func() {
			if refresh != nil {
				refresh()
			}
			switch st.State {
			case jobs.Succeeded:
				a.notify(L.JobDone(st.Title), false)
			case jobs.Failed:
				a.notify(L.JobFailed(st.Title), true)
			}
			a.changed()
			a.jobsChanged()
		})
	}()
}

// jobFinished notifies the system when the window may not be in front.
func (a *App) jobFinished(st jobs.Snapshot) {
	if a.host == nil || st.Ended.Sub(st.Started).Seconds() < 20 {
		return
	}
	if st.State == jobs.Failed {
		a.host.Notify(st.Title, L.JobFailed(st.Title))
	} else if st.State == jobs.Succeeded {
		a.host.Notify(st.Title, L.JobDone(st.Title))
	}
}

// friendlyError turns an error into text for the interface; the raw
// command and exit code stay in the job log.
func friendlyError(err error) string {
	if err == nil {
		return ""
	}
	if err == context.Canceled {
		return L.JobStateCancelled()
	}
	msg := err.Error()
	// A command that failed without a message would show its command line
	// and exit code; the main interface says so in words instead.
	var ee *procexec.ExitError
	if errors.As(err, &ee) && strings.TrimSpace(ee.Stderr) == "" {
		return strings.TrimSpace(strings.Replace(msg, ee.Error(), L.ErrNoMessage(ee.Name), 1))
	}
	// procexec.ExitError: "wsl.exe args: exit code N: message" → message.
	if i := strings.LastIndex(msg, ": exit code "); i >= 0 {
		rest := msg[i+len(": exit code "):]
		if j := strings.Index(rest, ": "); j >= 0 {
			msg = rest[j+2:]
		}
	}
	if i := strings.Index(msg, "\nError code:"); i >= 0 {
		msg = msg[:i]
	}
	return strings.TrimSpace(msg)
}

// cancelJob cancels a running job by its ID.
func (a *App) cancelJob(id int) {
	if j := a.k.Jobs.Get(id); j != nil {
		j.Cancel()
	}
}

// tasksView is the Tasks page: running jobs with progress and Cancel,
// finished ones with their result, the log of each.
func (a *App) tasksView() {
	a.head(paneHead{title: L.NavTasks(), sub: func() string { return L.TasksAbout() }, actions: func() {
		ui.Button(L.JobsClear()).Disabled(func() bool {
			a.jobRev.Get()
			return len(a.k.Jobs.List()) == a.k.Jobs.Active()
		}).OnClick(func() { a.k.Jobs.ClearFinished(); a.jobsChanged() })
	}})
	body(true, func() {
		ui.Dynamic(func() {
			a.jobRev.Get()
			list := a.k.Jobs.List()
			if len(list) == 0 {
				emptyState(iconTasks, L.JobsNone(), L.TasksEmpty(), nil)
				return
			}
			for _, st := range list {
				a.taskCard(st)
			}
		})
	})
}

// taskCard is one job: its state, title and time, progress or result, and
// the end of its log.
func (a *App) taskCard(st jobs.Snapshot) {
	ui.Column().Style(cardLook, fill, s.Gap(10)).Children(func() {
		ui.Row().Style(rowGap, fill, s.Gap(10)).Children(func() {
			switch st.State {
			case jobs.Running:
				ui.Spinner().Style(sq(16))
			case jobs.Succeeded:
				ui.Icon(iconCheck).Style(sq(16), s.TextColor(colGood))
			case jobs.Failed:
				ui.Icon(iconAlert).Style(sq(16), s.TextColor(colDanger))
			default:
				ui.Icon(iconClose).Style(sq(16), s.TextColor(colMuted))
			}
			ui.Text(st.Title).Style(textBold, grow, oneLine)
			small(st.Started.Local().Format("15:04:05"))
			if st.State == jobs.Running {
				id := st.ID
				ui.Button(L.Cancel()).OnClick(func() { a.cancelJob(id) })
			}
		})
		switch st.State {
		case jobs.Running:
			progress(st)
			if st.Step != "" {
				small(st.Step)
			}
		case jobs.Failed:
			errorText(friendlyError(st.Err))
		case jobs.Cancelled:
			small(L.JobStateCancelled())
		}
		if log := strings.TrimSpace(st.Log); log != "" {
			if len(log) > 4000 {
				log = "…" + log[len(log)-4000:]
			}
			console(log, 180)
		}
	})
}

// progress is a job's bar: its share done, or moving while unknown.
func progress(st jobs.Snapshot) {
	if st.Progress >= 0 {
		bar(6, seg{st.Progress, colAccent})
		return
	}
	ui.ProgressBar(-1.0).Label(st.Title).Style(fill)
}

// console is dark monospace text, as the design's log view: errors in red,
// the rest light.
func console(text string, maxH float32) ui.Element {
	return ui.ScrollView().Style(fill, s.MaxHeight(maxH), s.Padding(10, 12), s.Radius(radiusCard), s.Background(colConsole)).Children(func() {
		for _, line := range strings.Split(text, "\n") {
			col := colConsoleInk
			l := strings.ToLower(line)
			switch {
			case strings.Contains(l, "error") || strings.Contains(l, "fail"):
				col = colConsoleErr
			case strings.Contains(l, "warn"):
				col = colReclaim
			}
			ui.Text(line).Style(mono, s.FontSize(12), s.TextColor(col)).Selectable()
		}
	})
}
