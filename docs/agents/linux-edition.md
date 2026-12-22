# Linux edition

Moved word for word from `AGENTS.md` on 2026-12-15 so `AGENTS.md` stays short enough for every agent to load whole. These rules still apply. The short working rules are in [`AGENTS.md`](../../AGENTS.md); every moved section is listed in [the index](README.md).

## Linux edition
- Plan and phase status: docs/LINUX_PLAN.md. Windows file names, the Windows updater, saved data and behaviour must not change for Linux work.
- In Linux window mode the session token reaches only the window the app opened (one-time window code sent by same-origin POST to `/launch` and `ntk_window` cookie, `browser_launch_gate.go`). Never serve the token in a page without that check, and never launch a browser with `--no-sandbox` or similar.
- Releases include `Network_Toolkit_<ver>_Linux_x86_64.tar.gz` and `_Linux_aarch64.tar.gz`; `build.sh` builds them and `github_release.py package` needs `--linux-x86-64` and `--linux-aarch64`.
- `build.sh` pins `GOTOOLCHAIN=local`; if the system Go is older than go.mod, put the matching toolchain first on PATH.
