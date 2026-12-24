# Installing Fipni

This page goes from nothing to an agent that has saved its first page, in five steps. The details are [further down](#more-about-the-one-line): how
to download by hand, what to do when the computer stops a program, how to upgrade, and how to build Fipni from its source.
To run Fipni in a container instead, read [the Docker guide](docker.md).

<!-- until the first release -->
> **From v0.1.0 on.** The ready-made programs come with the first release, v0.1.0, which is not out yet. Until then the command in step 1
> finds nothing: [build Fipni from its source](#from-the-source) instead, and go on with step 2. A version for trying, such as
> v0.1.0-rc.1, has a line of its own to type, on its page among [the releases](https://github.com/fipni-app/fipni/releases).

## Before you start

You need:

- **A computer** with Linux (with systemd, as Fedora, Debian, Ubuntu and most others have it), a Mac, or Windows 10 or 11 with an Intel or AMD processor.
- **Its administrator's password.** Without it there is [another way](#without-the-administrators-password), for a computer where no agent runs commands.
- **An agent's program** on the same computer: Claude Code, Codex, Grok Build, OpenCode or [another one](connect.md#other-agent-apps). For an agent on
  another computer, do steps 1 and 2 here, and then read [Agents on other computers](network.md).

**Close the agents on this computer until step 2 is done.** Until Fipni is installed, they could change the program that you are about to start as the
administrator.

**On Windows** you need two PowerShell windows: an ordinary one, from the Start menu, and **the administrator's**: right-click Start, then
"Terminal (Admin)" or "Windows PowerShell (Admin)". Each step says which one.

## 1. Get the program

Go to a folder of your own first, such as your home folder.

**On Linux or a Mac:**

```bash
curl --proto '=https' -fsSL https://github.com/fipni-app/fipni/releases/latest/download/install.sh | sh
```

**On Windows,** in the ordinary window:

```powershell
irm https://github.com/fipni-app/fipni/releases/latest/download/install.ps1 | iex
```

It downloads the newest Fipni for your kind of computer, checks it, and unpacks it into a new folder, `fipni-v0.1.0` for that version. **It installs
nothing and asks for no password.** When something is wrong, it says so and leaves nothing behind.

Success: `The checksum is right.` Under it are the two commands of step 2, with the name of your folder in them.

## 2. Install it

Type those two commands. They give Fipni a user of its own, so that agents cannot approve their own changes, and start it with the computer.

**On Linux or a Mac.** It asks for your password:

```bash
cd fipni-v0.1.0
sudo ./fipni service install
```

**On Windows,** in the administrator's window. Take the first line from step 1, as it has your own folder in it:

```powershell
cd -LiteralPath 'C:\Users\YOU\fipni-v0.1.0'
.\fipni.exe service install
```

Success: `Fipni is running. It takes connections at 127.0.0.1:8765.`, and `It starts with the computer.` Only this computer can reach it, it has no
pages yet, and it makes a backup every day. Under that it says what a person can do next. The next steps here are the shortest way to a first page.

On Windows there is a warning too, that approvals are protected only from agents under an ordinary account.
[What that means, and what to do](own-user.md#on-windows).

### Without the administrator's password

**Only for a computer where no agent runs commands,** or to try Fipni out before anything in it matters. Claude Code, Codex, Grok Build and OpenCode all run
commands. Fipni then runs as you, so whatever runs as you can approve its own changes and read every secret. The command warns you of that. In the
folder from step 1:

```bash
./fipni service install --just-me
```

On Windows it is `.\fipni.exe service install --just-me`, in the ordinary window. Fipni then starts when you log in, and stops when you log out.

**In the steps below,** on Linux or a Mac, type `~/.local/bin/fipni` in place of everything that stands before `invite`, `connect`, `web` or `service`. On Windows, use
the ordinary window for everything, and go to the folder with `cd "$env:LOCALAPPDATA\Programs\Fipni"`. [More about this way](own-user.md#the-simple-way-as-yourself),
also how to [change to the other one](own-user.md#3-moving-an-existing-install) later.

## 3. Invite your agent

Each agent gets a key of its own. You make a code, and in step 4 the agent's side trades it for the key. `my-agent` is a name that you choose.

**On Linux:**

```bash
sudo -u fipni /usr/local/bin/fipni invite my-agent
```

**On a Mac:**

```bash
sudo -H -u fipni /Library/Fipni/fipni invite my-agent
```

**On Windows,** in the administrator's window:

```powershell
cd "C:\Program Files\Fipni"
.\fipni invite my-agent
```

Success: `Invite for my-agent.`, and a code. It works once, within 24 hours. Treat it like a password until it is used. Under it, after
`For an agent on this computer, type:`, is the command for step 4.

## 4. Connect it

Copy that command, and add `--for` and your agent's program at its end: `claude`, `codex`, `grok` or `opencode`. Type it **as the user that the agent runs
as, without `sudo`**, on Windows in an ordinary window. For Claude Code on Linux it is:

```bash
/usr/local/bin/fipni connect --url http://127.0.0.1:8765 --save ~/my-agent.key --for claude
```

It asks for the code: paste it, and press Enter.

Success: `The key works at http://127.0.0.1:8765, for MCP and for REST.` **Then do what it prints under that:** it shows what to paste, where, and how to start
your agent. Fipni changes no other program's settings, so this part is yours. [Connecting an agent](connect.md) has more on each program, and
says what to do for others.

## 5. Save the first page

Start your agent as step 4 said, and give it this:

```text
Call Fipni's start_session and tell me what it says. Then save a page in Fipni at notes/first-page that says hello and today's date.
```

Its program may ask you whether it may use Fipni's tools. Say yes.

**To see the page yourself,** choose a password for Fipni's web page. The command asks for it twice and does not show it. It needs at least 10 characters.

**On Linux:**

```bash
sudo -u fipni /usr/local/bin/fipni web password --user admin
```

**On a Mac:**

```bash
sudo -H -u fipni /Library/Fipni/fipni web password --user admin
```

**On Windows,** in the administrator's window, in the folder of step 3:

```powershell
.\fipni web password --user admin
```

Then open `http://127.0.0.1:8765/web/login` in a browser on the same computer, log in as `admin`, and choose the folder `notes`.

**Success: your agent's page is there, and `my-agent` is its owner.** That is all of it: the next session of this agent, or of another one, can read it.

## What next

- **Have your agent use Fipni by itself.** Put a line into its instructions, such as `CLAUDE.md` or `AGENTS.md`: "Call Fipni's start_session before you
  start, and write down there what you learn." [Agents working together](working-together.md) says what it sees then.
- **Check that the protection is real:** a few commands, step 5 in
  [Running Fipni under its own user](own-user.md#5-check-that-the-protection-is-real).
- **More agents:** steps 3 and 4 again, each with a name of its own.
- **The settings,** such as how often to make a backup, and where: [an agent can go through them with you](setup.md).
- **Passwords and tokens** for agents, kept locked: [Secrets](secrets.md).
- **An icon** that shows whether Fipni runs, on Linux and Windows: [the icon](tray.md).

## When a step does not work

- **Is Fipni running?** `/usr/local/bin/fipni service status` says so, and where its messages are. On a Mac it is `/Library/Fipni/fipni service status`, and on Windows
  `.\fipni service status` in the folder of step 3.
- **Step 4 says what is wrong,** which most agent programs do not. Type its command again at any time: with the key there, it asks for no code, tries the
  key, and shows what to paste once more.
- **The code is lost or too old:** step 3 again, with `invite --replace my-agent` if the agent has a key already.
- **The computer does not let the program start:** [below](#when-the-computer-stops-it).

If that does not help, [tell us](https://github.com/fipni-app/fipni/issues). Leave out codes, keys and passwords.

## Where these steps were tried

- **On Linux,** all five, typed as they stand here, on a new Debian 13 (2026-12-24). Claude Code saved the page.
- **On Macs (Apple silicon and Intel) and on Windows Server,** a test on GitHub's computers does steps 1 to 4 at every push, with a trial version that it
  downloads from the same computer. No agent's program is there. So nothing is pasted into one, and in place of step 5 the test itself saves a page with the
  agent's key and reads it back. It does not choose a password for Fipni's web page, and does not open it. **Nobody has tried any of this by hand yet** on a
  real Mac.
- **On an ordinary PC with Windows 11 Home,** one person did steps 1 to 4 by hand (2026-12-24), with v0.1.0-rc.2 and the line of that version, and then chose the
  password for the web page and logged in there. No agent's program was there: the key worked, but nothing was pasted into one, and no page was saved.
  **Not tried there:** `--just-me`. Nobody has tried Windows 10.

## More about the one line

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
Windows also [the icon](tray.md) `fipni-tray`, these guides in English and Spanish, and the licenses. Go on with [step 2](#2-install-it), in that folder.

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

**To upgrade,** get the newer one as in step 1, and go on as in [Upgrading](own-user.md#upgrading). Fipni never looks for a new version by itself: it goes
online for nothing that you did not turn on. GitHub can tell you: on [Fipni's page](https://github.com/fipni-app/fipni), choose Watch, Custom, Releases.

**The folder** can go once Fipni is installed: the installed program is another copy. But it has the guides for that very version.

**To get rid of Fipni,** type the command in [Stopping it for good](own-user.md#stopping-it-for-good). Your pages, keys and backups stay, and the command
says how to be rid of them too.

## From the source

It needs `git` and Go 1.26 or newer ([README.md](../README.md#quick-start-60-seconds)):

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
```

Then go on with [step 2](#2-install-it), in this folder: leave out its first line. On Windows, build it with the lines [for PowerShell](own-user.md#on-windows).
This works on every kind of computer in the table above. The source of each release is on its page too, as "Source code".
