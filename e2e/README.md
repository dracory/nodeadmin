# E2E browser tests

Driver: **chromedp** (`github.com/chromedp/chromedp`). chromedp does
NOT auto-download a browser — a Chrome, Edge, or Chromium binary must
be present. `NODEADMIN_E2E_BROWSER` points at one explicitly; when
unset the suite searches PATH (`google-chrome`, `chromium`,
`microsoft-edge`, …) and common `/mnt/c` Windows install paths, and
skips if nothing is found.

Run:

```bash
go test -v -tags e2e ./e2e/...
```

The suite is excluded from `go test ./...` by the `e2e` build tag.

Every test boots its own nodeadmin instance on an ephemeral
`httptest` listener over a temporary SQLite file — same Options
wiring a host app uses (store + engine + `nodeadmin.New` mounted
at "/"). No manual server, no shared data dir.

## Scenarios

- `TestSectionPagesRender` — every `?controller=` page (home,
  workflows, nodes, messages, editor, settings) renders the top bar
  (`.na-topbar`) and section quick nav (`.na-quicknav`) with no
  console errors.
- `TestEditorCreateSavePersist` — editor loads, Add Node palette lists
  node types, create workflow → add node → save → persists across a
  reload (verified via API + explorer tree).
- `TestDeployRestartResume` — httpTrigger→httpResponse flow deployed,
  status `running`, listener serves; server rebuilt on the same DB →
  `ResumeDeployed` brings it back (deployed-flag regression).
- `TestSettingsMountsAndSaves` — settings Vue app mounts, maxSteps
  override saves and persists.

## Environment variables

- `NODEADMIN_E2E_BROWSER` — path to a browser binary; unset searches
  PATH and common install locations (test skipped if none found).
- `NODEADMIN_E2E_WINDOWS_TMP` — required when the binary is a Windows
  `.exe` under WSL: a WSL path under `/mnt/c` for the browser profile
  (e.g. `/mnt/c/Temp`). The browser is then spawned on a random debug
  port with `--headless=new` and chromedp connects via the remote
  allocator.
- `NODEADMIN_E2E_HOST` — host the browser uses to reach the test server;
  defaults to `127.0.0.1` (correct under WSL mirrored networking).
  On NAT-mode WSL set it to the VM interface IP (`hostname -I`).

Example (WSL + Windows Edge, as verified):

```bash
NODEADMIN_E2E_BROWSER="/mnt/c/Program Files (x86)/Microsoft/Edge/Application/msedge.exe" \
NODEADMIN_E2E_WINDOWS_TMP=/mnt/c/Temp \
go test -v -tags e2e ./e2e/
```

## Linux Playwright headless shell without system browser libraries

A Playwright-downloaded Linux headless shell also works. On a minimal
WSL image it may fail because NSPR/NSS/ALSA are absent system-wide. Those
libraries can be downloaded and extracted locally without sudo:

```bash
mkdir -p /tmp/nodeadmin-e2e-libs/root
cd /tmp/nodeadmin-e2e-libs
apt download libnspr4 libnss3 libasound2t64
for pkg in ./*.deb; do dpkg-deb -x "$pkg" root; done
```

Then point the loader at the extracted library directory and the test at
the headless-shell binary. This exact command was verified on Ubuntu
24.04 WSL with Playwright chromium_headless_shell-1248:

```bash
cd <nodeadmin repo>
LD_LIBRARY_PATH=/tmp/nodeadmin-e2e-libs/root/usr/lib/x86_64-linux-gnu \
NODEADMIN_E2E_BROWSER="$HOME/.cache/ms-playwright/chromium_headless_shell-1248/chrome-headless-shell-linux64/chrome-headless-shell" \
go test -v -tags e2e ./e2e/ -run '^TestEditorInjectSchemaForm$' -count=1
```

If the Playwright cache uses a different chromium revision, substitute
that directory name. The same `LD_LIBRARY_PATH` prefix works for the
full-suite command.
