# WSLPilot UI design

Static HTML mockups of WSLPilot's screens (interface 2.0). Open `index.html` in a browser; the
sidebar and the in-page links move between screens. They are a design reference for the MyGo
native UI, not code the app runs.

The editable source is the design canvas "WSLPilot UI design 2.0"
<https://claude.ai/artifact/MMTirYFbdSDBHJXLAA6UTt>. These files are an exported copy (the
canvas's `.dc.html` screens with their canvas script replaced by plain open/close handlers); when
the canvas changes, re-export them rather than editing both.

| File | Screen |
|---|---|
| `Direction.html` | Design direction: the page template, tokens, object identity, action levels |
| `index.html` | Dashboard |
| `DashboardDark.html` | Dashboard in the dark theme (other screens swap the same tokens) |
| `WSL.html` | WSL distributions: master list, object page, the compact dialog with its steps |
| `DistroSettings.html` | Distribution settings: `wsl.conf` and `.wslconfig` as grouped rows |
| `Containers.html` | Containers grouped by Compose project, with the log console |
| `Compose.html` | Compose project: service cards, data, unsupported-key errors |
| `Volumes.html` | Volumes and the TAR import drawer |
| `Backups.html` | Backups, restore view: sources, version timeline, restore card |
| `Plans.html` | Backups, plans view |
| `Settings.html` | The Settings sheet |

## Rules the mockups show

- Every page uses one template: a header (title, one line of context, one primary action), a
  toolbar (view switch, filters, search), then the body; list pages are master and detail.
- Objects have an identity: a colored tile, a state (dot and word) and an object page (title, a
  strip of figures, tabs).
- Actions come in levels: the primary button, a command bar with words, then the "⋯" menu.
  Unregister and delete live at the end of a page and still offer a backup first, on by default.
- Figures before sentences: space is drawn as bars and meters; errors are one plain sentence, and
  command lines go to the log.
- Unsupported Compose keys are errors, never ignored; a project's backend never switches on its
  own.
- Backups are restore-first: any folder, archive, `wsl --export` file or incremental repository can
  be opened, checked and restored, including ones from another PC, which stay read-only.

Sample names, sizes and times in the mockups are illustrative.

Not drawn: Terminal, Tasks, Images, Networks, first-run setup (the app follows the same template).
