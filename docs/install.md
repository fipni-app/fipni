# Getting Fipni

This page is about getting the program onto your computer. How it is then installed, so that it runs by itself and
approvals are real, is in [Running Fipni under its own user](own-user.md). For a container, read [the Docker guide](docker.md).

<!-- until the first release -->
> **From v0.1.0 on.** The ready-made programs come with the first release, v0.1.0, which is not out yet. Until then the
> commands in the first two parts find nothing: [build Fipni from its source](#from-the-source).

## With one line

It is for Linux, for Macs, and for Windows 10 and 11 with an Intel or AMD processor. Go to a folder of your own first, such as your home folder.

**On Linux or a Mac:**

```bash
curl --proto '=https' -fsSL https://github.com/fipni-app/fipni/releases/latest/download/install.sh | sh
```

**On Windows,** in an ordinary PowerShell window:

```powershell
irm https://github.com/fipni-app/fipni/releases/latest/download/install.ps1 | iex
```

It downloads the newest Fipni for your kind of computer, checks it, and unpacks it into a new folder, `fipni-v0.1.0` for
that version. **It installs nothing and asks for no password.** Success: `The checksum is right`, and under it the two commands that
install Fipni, for you to type. They are step 1 of [the next guide](own-user.md#1-install), or on Windows of [its own part](own-user.md#on-windows).

When something is wrong, it says so and leaves nothing behind.

- **To read the script first,** put the address in the line into your browser: that downloads the script and runs nothing. Open it in a text editor.
  It is short, and says what it does.
- **Another version than the newest:** on Linux and a Mac, put `FIPNI_VERSION=v0.1.0` in front of `sh`; on Windows, type
  `$env:FIPNI_VERSION = 'v0.1.0'` first.
- **In Spanish:** the same with `FIPNI_LANG`, and `es`. On Linux and a Mac it follows the language of your system by itself.

## By hand

On [the page with the releases](https://github.com/fipni-app/fipni/releases), download the file for your computer and the file
`SHA256SUMS`:

| Your computer | The file, for v0.1.0 |
|---|---|
| Linux, Intel or AMD | `fipni-v0.1.0-linux-amd64.tar.gz` |
| Linux, ARM with 64 bits, such as a Raspberry Pi 4 or 5 | `fipni-v0.1.0-linux-arm64.tar.gz` |
| Mac with Apple silicon (M1 or newer) | `fipni-v0.1.0-macos-arm64.tar.gz` |
| Mac with an Intel processor | `fipni-v0.1.0-macos-amd64.tar.gz` |
| Windows, Intel or AMD | `fipni-v0.1.0-windows-amd64.zip` |

Check it, in the folder with both files. On Linux:

```bash
sha256sum -c --ignore-missing SHA256SUMS
```

On a Mac:

```bash
shasum -a 256 -c --ignore-missing SHA256SUMS
```

Success is the file's name and `OK`. The list has a line for every computer's file, and `--ignore-missing` leaves out those that you did not
download. In PowerShell, compare what this shows with the line in `SHA256SUMS`; capital letters do not matter:

```powershell
Get-FileHash .\fipni-v0.1.0-windows-amd64.zip
```

Then unpack it: `tar -xzf` and the file's name, or on Windows right-click it and choose "Extract All". In the folder are the program, on Linux and
Windows also [the icon](tray.md) `fipni-tray`, these guides in English and Spanish, and the licenses.

## What the check shows, and what it does not

The **checksum** is a number that is calculated from every byte of a file. If a byte changes on the way, it is another number. So it finds a
download that is damaged, or that was exchanged on the way.

- **It does not help against someone who can change the release itself,** such as a thief of our account on GitHub: they would change the
  list too.
- **Between the download and the install, the program lies in your folder.** Whatever runs as you, agents included, can change it there, and you
  then start it as the administrator. Stop the agents on that computer until it is installed. The same holds for a Fipni that you build yourself.

## When the computer stops it

The programs are **not signed**: a signature that Apple and Microsoft accept costs money each year. What was downloaded with the one line
is not stopped for that on a Mac, nor on most Windows computers. What was downloaded **with a browser** gets a mark, "from the internet":

- **On a Mac** it says that Apple cannot check the program, and does not start it. Take the mark off, in the unpacked folder:
  `xattr -d com.apple.quarantine fipni`.
- **On Windows,** take the mark off before you unpack: right-click the zip file, choose Properties, and tick "Unblock".
- **Smart App Control,** a part of some Windows 11 computers, can stop every program that is not signed, whichever way it came, and has no button
  for "run it anyway". Windows' settings say whether it is on: search for "Smart App Control". Then Fipni runs on that computer only when it is
  turned off, for every program. We do not advise that: use another computer, or [a container](docker.md).

We have not tried these three ourselves; they are from what Apple, Microsoft and others write.

## Upgrading, and getting rid of it

**To upgrade,** get the newer one in the same way, and go on as in [Upgrading](own-user.md#upgrading). Fipni never looks for a new version by itself: it goes
online for nothing that you did not turn on. GitHub can tell you: on [Fipni's page](https://github.com/fipni-app/fipni), choose Watch, Custom, Releases.

**The folder** can go once Fipni is installed: the installed program is another copy. But it has the guides for that very version.

## From the source

It needs `git` and Go 1.26 or newer ([README.md](../README.md#quick-start-60-seconds)):

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
```

This works on every kind of computer in the table above. The source of each release is on its page too, as "Source code".
