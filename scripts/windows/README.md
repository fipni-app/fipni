# Windows Easy Installer (Proposal)

Two zero-dependency options to let Windows users install and start Fipni with a double-click:

## 1. Double-click graphical wizard (`Install-Fipni.cmd` + `Install-Fipni.ps1`)

Place `Install-Fipni.cmd` and `Install-Fipni.ps1` alongside `fipni.exe` and `fipni-tray.exe` (or run from `scripts/windows/` after building in the repo root):

- Built-in Windows PowerShell 5.1 (`%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe`) + WPF UI (zero external dependencies, 100% offline, auto-detects EN/ES).
- Closes any running `fipni-tray.exe` before copying files so upgrades never fail on locked binaries.
- Captures and displays full stdout/stderr and exit code from `fipni service install` so installation steps and errors are never hidden.
- In Simple mode (`--just-me`), obtains the real one-time `/web/setup?code=...` link from `fipni web` before opening the browser; in Isolated user mode, shows the exact next steps printed by `fipni service install`.

## 2. Single-file `.exe` installer (`fipni.iss`)

For releases on GitHub Actions (`windows-latest`, where Inno Setup `iscc` is preinstalled):

```powershell
iscc /DFipniVersion=v0.1.0 /DBinDir=dist\fipni-v0.1.0-windows-amd64 scripts\windows\fipni.iss
```

- Locks the install path to `C:\Program Files\Fipni` (`DisableDirPage=yes`) as expected by `fipni service`.
- Stops any running `fipni-tray.exe` and existing Fipni service before replacing binaries (`PrepareToInstall`).
- Checks the exit code of `fipni.exe service install` and reports failures clearly (`CurStepChanged`).
- On uninstall, stops `fipni-tray.exe`, removes its `Run` / `StartupApproved` autostart entries, and runs `fipni.exe service uninstall`.
- Launches `fipni-tray.exe` with `runasoriginaluser` so it never runs elevated.
