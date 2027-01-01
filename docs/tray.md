# The icon in the corner of the screen

`fipni-tray` is a small program that shows an icon, a key, where the clock is. It says whether Fipni runs, opens the web page, and turns
Fipni on and off with a click. You do not need it: `fipni service` does the same in a terminal.

It is for Linux and Windows. On a Mac there is no icon yet. It lies next to `fipni` in [what you downloaded](install.md).

## Starting it

**On Linux,** double-click `fipni-tray` in that folder, or type there:

```bash
./fipni-tray &
```

You can close the terminal afterwards. The icon stays.

**On Windows,** double-click `fipni-tray.exe` in that folder. Windows puts new icons behind the `^` next to the clock. Pull it from there
onto the taskbar if you always want to see it.

It is the icon of the Fipni on this computer. Start it as yourself, without `sudo` and not as the administrator.

## What the icon says

| The key | It means |
|---|---|
| in color | Fipni runs |
| gray, with a line through it | Fipni is off, or not installed as a service. The menu says which |
| gray, with a "!" | Fipni stopped by itself, with an error. The menu has the command that shows why |

It asks how Fipni is every ten seconds, and when you open the menu. No message pops up.

## The menu

- **Open the web page** opens [the page for people](web.md) in your browser. You log in there as always: the icon knows no password.
- **Open in app window** opens the web page in a clean standalone browser window (Microsoft Edge or Google Chrome `--app` mode, with no address bar or tabs), falling back to your default browser if neither is installed.
- **Turn Fipni off** stops it until you turn it on again, or until the computer starts the next time. With [the simple way](own-user.md#the-simple-way-as-yourself),
  until your next login. Agents get no answer in that time, and nothing is lost. To keep only the agents out,
  while the web page stays on, there is `fipni stop`: it refuses them everything, reading too.
- **Start when I log in** has the icon come by itself. It is off at first. With the tick, a copy of the program goes to your own programs: on Linux to
  `~/.local/bin`, on Windows to `%LOCALAPPDATA%\Programs\Fipni`. So the folder of the download can go.
- **Close this icon** closes the icon only. Fipni goes on running.

Starting `fipni-tray --open` (used by the Windows Start Menu shortcut) also opens the web page as soon as Fipni is found running — or right away if the icon is already running.

A Fipni that you started by hand with `fipni serve`, or in Docker, is shown when it is at the usual address, `127.0.0.1:8765`. It cannot be turned
off from here. When Fipni is installed as a service too, and that one is off, the web page cannot be opened from here either: the icon cannot
tell who answers in its place, and you would type your password there.

## Why it asks for your password

When Fipni runs [under its own user](own-user.md), only the administrator can turn it on or off. So your system asks you in its own window: Linux for
your password, Windows whether you agree. It asks each time. The icon never sees the password, and what you allow is one command, `fipni service restart` or
`fipni service stop`. With the simple way nothing is asked.

**Say yes only when you have just clicked.** The icon is a program of yours, and an agent that can run commands as you can do with it what you can,
or show a window that looks the same. When a window asks for your password and you did not click, close it.

The icon has no key to Fipni. It cannot approve anything, and cannot read or change a page.

## When it does not turn Fipni on or off

- **"Your system did not give the administrator's rights", on Linux:** the password was wrong, or yours is not one that counts here, or there is no
  window to ask for it, as on some small desktops. Your system does not tell the icon which. The menu shows the command to type instead.
- **"Somebody other than the administrator can change …":** what you agree to is run with the administrator's rights. So the installed program must be
  one that nobody else can exchange, and the icon looks at that each time, before it asks you. The menu names the file or the folder. Do not run that
  program with `sudo` either. On Linux, `ls -ld` and the name show whose it is. Give it back to the administrator, for a folder with
  `sudo chown root:root FOLDER` and `sudo chmod go-w FOLDER`, and then [install Fipni again](own-user.md) from a download of yours that you trust.

## When there is no icon

- **GNOME** has no place for such icons by itself, and the program says so. The extension "AppIndicator and KStatusNotifierItem Support" adds one; Ubuntu has it
  already. KDE, Xfce and Cinnamon need nothing. That is what others write: we have not tried each of them.
- **"There is no desktop here":** this computer has none, or you came in over the network, as with SSH. `fipni service` does the same in a terminal.
- **"The icon is there already":** there is one only. On Windows, look behind the `^`.
- **"The icon was started as the administrator", on Windows:** it runs other programs of yours, and those would get the administrator's rights without a
  question. Close that window and start it with a double-click. An account that is always the administrator has no other way, and there it starts.

On Windows, a small window says these things after a double-click.

**Tried by hand on one ordinary PC** with Windows 11 Home (2026-12-24, v0.1.0-rc.2): the icon next to the clock, its menu, opening the web page, turning Fipni
off and on with Windows' question, and two of these small windows. **Nobody has tried there yet:** "Start when I log in", and the icon of a Fipni that was
installed with `--just-me`.

## Upgrading it, and getting rid of it

**To upgrade,** close the icon and start the one from the new download. With the tick for the login, it takes the place of the older copy by itself.

**To get rid of it,** take the tick off and close the icon. Then delete the copy, if there is one: `~/.local/bin/fipni-tray`, or on Windows
`%LOCALAPPDATA%\Programs\Fipni\fipni-tray.exe`. Fipni does not need it.

## From the source

```bash
CGO_ENABLED=0 go build -o fipni-tray ./cmd/fipni-tray
```

On Windows, `-ldflags "-H=windowsgui"` and a name that ends in `.exe` go with it. Without the first, a black window stays open next to the icon.
