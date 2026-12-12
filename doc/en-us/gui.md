# GUI

How the WSLPilot window is built (`internal/gui`, `cmd/wslpilot`) with MyGo 1.0's retained,
signal-based UI. The pages follow interface 2.0 in `design/`; the window shell, the settings sheet and the update flow follow the same patterns as
the MyGo apps Kyokai and EasyTier MyGo. Rules for writing views are in `architecture.md`
("UI thread") and `.agents/skills/mygo-maintenance`.

## Window shell

| Part | Behavior |
|---|---|
| Frame | The system title bar is hidden (`gui.TitleBarOptions`); the window background is Mica. The sidebar is drawn on the Mica, the page on a pane beside it, 8 px from the window's edges (4 px from the sidebar) with 4 px corners on Windows and Linux (12 px on macOS), so its corners never bulge past the window's (as Kyokai, `paneCorner`). |
| Pane header | Title and one line of context (a sub-page puts its parent above it as a link: "Compose · 3 projects ›"); it is the title bar: drag to move, double-click to maximize. The page's commands sit on its right, ending in its one primary button, then WSLPilot's own minimize, maximize (with snap layouts) and close buttons on Windows. |
| Sidebar | App icon (the penguin) and name with the fold button; "Search or run" (Ctrl+K) opens the command palette; Dashboard, then the pages in groups — Workloads (WSL, Containers, Compose, each with a count), Data (Volumes, Backups), Tools (Terminal, Tasks with an accent count of running jobs). At the bottom: whether WSL is ready, Settings, and the appearance toggle (system → light → dark). The current page is a white pill. Folded it is a rail of icons with the names in tooltips (`sidebarRail`). |
| Command palette | Ctrl+K or the sidebar search: go to a page, open a terminal in a distribution, install, run a container, import a TAR, shut WSL down, open Settings, check for updates (`palette.go`, MyGo `ui/command`). |
| Close | Keeps WSLPilot in the tray unless Settings › General says Quit; the first time, a notification says where it went (`closeHinted`). |
| Tray | Open WSLPilot, Check for updates (opens Settings at About & updates and checks), Quit. |
| Start hidden | At sign-in unless Start in the tray is off (`loginWindow`), and after an update that was installed while the window was closed (`relaunchHidden`). |

## Settings sheet

Settings is a sheet over the whole window, not a page. On its left are a search field and the
sections in groups; on its right, the chosen section as rows: an icon tile, a title, one sentence,
and the control.

| Group | Section | Rows |
|---|---|---|
| Preferences | General | Appearance, language (same as Windows, English, 简体中文; changes at once), open at sign-in, start in the tray (at sign-in the window stays closed; off: it opens), closing the window (keep in tray or quit) |
| This computer | Backups & agent | Background agent, default backup folder, volume helper image |
| This computer | WSL Containers | Data location (move), restart the session, the `settings.yaml` form |
| WSLPilot | About & updates | Version and source code, open source licenses, updates, the data folder |

Search matches row titles and sentences; choosing a result opens its section, scrolls to the row
and tints it for a moment.

## Updates

WSLPilot updates itself in the app; MyGo's update window plugin is not used. Releases are signed
(`mygo.json` `updates`, see `ci-cd.md`), and only an installed copy can update
(`Updater.Enabled`): a portable or development build shows "Updates are not available in this
build."

| Setting | Behavior |
|---|---|
| Check for updates daily | On by default. A loop checks once a day while WSLPilot runs (the first time 10 s after start when due) and notifies once per new version (`announcedVersion`). |
| Install updates automatically | Never (default), when the computer has been idle 15 minutes, or every day at a chosen hour. Only when no job runs; a failed attempt waits 6 hours. |
| Install and restart | Downloads with progress, verifies the signature, installs and relaunches; a window that was in the tray stays there. |

The update loop and `autoInstallDue` are in `internal/gui/update.go`; the preferences are in
`app-data.md`.

## Page template

Every page follows one template: the header (title, one line of context, one primary action),
an optional toolbar (view switch, filter chips, search), then the body. List pages are master and
detail: the list on the left, the chosen object's page on the right. An object page opens with a
hero (a colored tile with the object's initials or icon, its name, state pills, one line, and a
command bar: commands with words, the "⋯" menu, the primary command last), a strip of figures,
then tabs. Unregister and delete live in the "⋯" menu or a danger area at the end and go through
the confirmation dialog, which offers a backup first. Errors are one sentence; command lines and
exit codes go to the task's log.

## Pages

| Page | Contents |
|---|---|
| Dashboard | Four figures (distributions, containers, Compose projects, backups), each opening its page; disk usage as bars on one scale; recent activity (running jobs, results, the next planned backup); running now (distributions and containers with CPU and memory); quick actions. |
| WSL | The distribution list (filter, tile, default pill, state) and the chosen one's page: figures (version, on disk, used inside, last backup) and tabs Overview (disk: reclaim, sparse, move; with Windows: default, Windows Terminal profile, files, backup plan; the danger area), Backups and Settings. Compacting is a dialog with its steps and "Back up first". A distribution's settings open as their own page with a breadcrumb, a switch between `wsl.conf` and `.wslconfig`, grouped rows marked Changed, and a card of the changes to save. |
| Containers | Containers, Images and Networks as segments with counts; filter chips (all, running, stopped) and search; Clean up… removes stopped containers, unused networks and dangling (or all unused) images, and on request the volumes no container will use, never an added Compose project's, each backed up first. Containers are grouped by Compose project in one table (state, ports, CPU bar, memory, restart policy); the chosen container's page has Shell, Restart, Stop and more, and tabs Logs (a dark console with search, follow, timestamps and wrap), Details, Mounts and Environment. A session picker switches between WSLc sessions. |
| Compose | Project cards (tile, state, backend); a project page with a hero (Restart, Stop, Back up…, ⋯, Start or Apply), tabs Services (service cards: image, state, ports, CPU and memory, mounts), Data, `compose.yaml · N` (the editor with diagnostics on the offending lines and an issue list) and Logs, and beside them the Data summary and the Backend card. Unsupported keys show as an error callout with "Show in editor". The Data tab lists where the project keeps its data with the Volumes page's names: each volume (size, services, Open in Volumes) and bind folder (size, services, Show in Explorer), external volumes, and Storage… to keep a named volume in a volume or a Windows folder. Back up… first shows what the backup holds and whether the project stops. Remove containers… is `compose down`; Remove from WSLPilot… only forgets the project. |
| Volumes | The volume table grouped by owner (each Compose project, other volumes, Not in use) and the chosen volume's page: ownership callout, Used by, Details and Backups (its versions, Back up now). Export TAR, Back up, Compact for vhd volumes and Delete are its commands. Import TAR… opens a drawer from the right: the archive to import, a new volume or replacing a volume's contents after a safety backup, what the archive keeps exactly, and an entry-count check after import. A volume a Compose project owns is never "unused", even with the project down. Remove unused deletes the other volumes no container uses, backing each up first. |
| Backups | Restore and Plans as segments. Restore: the sources by kind (distributions, volumes, projects, containers) and the locations on the left, the chosen source's versions as a timeline grouped by day (kind, size added, note; right-click to check or delete, an incremental version merges into the next one), and a restore card on the right: what it holds, "Restore as" (a new copy, or over the original after a backup first), Check and Restore…. A project backup restores the whole project or one volume; backups from another computer stay read-only. Plans: plan cards (schedule, next run, the last runs as bars) and the chosen plan's details with Run now, Edit, Delete and its history; the plan editor names schedules and kinds in words and marks a volume already in a chosen project's backup. |
| Terminal | Tabs of shells in distributions, containers or PowerShell. |
| Tasks | Every job of this run with progress and log. |

## Building blocks

Layout numbers and colors are tokens in `internal/gui/style.go`; icons are Lucide SVGs in
`internal/gui/icons.go`. Shared pieces are in `parts.go`: `card`, `pill`, `dot`, `stateLine`,
`tile`, `bar`, `callout`, `emptyState`, `hero`, `statStrip`, `kv`, `button`, `iconButton`,
`moreButton`, `link`, `chip`, `segChoice`, `steps` and `dialogFrame`; `paneHead` (`shell.go`)
draws every page header and `dataRow` one data location (Compose page and backups).

Views follow MyGo 1.0's rules: a page function runs once; what changes is read in `ui.Dynamic`,
`ui.DynamicOn`, `ui.Show` or a property's function. Loaded data sits in plain fields of the page
structs and is published with `App.changed` (the `rev` signal); control values are signals.
`TestPagesFollowSignalRules` builds every page and fails on a signal written while a view builds
or read where nothing follows it.
