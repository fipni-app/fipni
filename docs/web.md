# The web page

Fipni has a simple web page for people: viewing **only shows, and never changes anything**.
The exceptions are **Dismiss** on the health page, which hides a tidy-up warning you have checked,
and **Unpause** there, which lets paused agents back in, **Log out**, which ends that browser's
session, the two buttons on **Signed-in devices**, which log out one browser or all of them, the
**theme** button, which remembers a light or dark look, and the [**Settings** page](#settings). It
loads nothing from the internet, and it speaks the language Fipni was started in (`FIPNI_LANG`).
Its footer links to Fipni's source code, as the license asks (see [LICENSE](../LICENSE)); the
link only leads there when clicked.

On a wide screen a folder list sits on the left, and the page being read sits on the right,
with breadcrumbs, search, the theme button and Log out along the top. On a narrow screen the
folder list folds into a **Menu**. With no theme chosen, the page follows the browser's light
or dark setting.

## What it shows

- **Pages:** browse the folders and read each page as formatted text (GitHub's Markdown), with
  its owner, tags, sources and who saved it when. Links between pages stay inside the web page;
  a page reached by an old path says it moved. A page that
  [was replaced](knowledge.md#when-something-no-longer-holds) says since when, with a link to the
  newer one. A page in a shared folder
  ([safety.md](safety.md#sharing-a-folder-between-agents)) says which folder, and which agents'
  edits do not wait for you; an earlier version does not say it. HTML or scripts written in a page are never
  shown or run: they are left out.
- **History:** for each page, every version with who saved it, when and why (an approval, an
  undo, a move, the trash), and each earlier version to read.
- **Health:** what is paused, if anything is: Fipni, by the kill switch, or an agent, by the runaway
  brake ([safety.md](safety.md#when-something-goes-wrong-the-kill-switch)), since when and by whom, each
  with an **Unpause** button that asks for the web password, like the [Settings](#settings) that matter
  (it ends the pause you saw, not one that began after you opened the page);
  the latest check (it runs each time Fipni starts, with every backup, and with `fipni check`); the
  latest backup, and when it failed, the last good one; how many lines the activity log has;
  the recent tries to log in to the web page (the last 50 that worked and the last 50 that did
  not, so a flood of wrong ones hides no login: when, the name, the address, how,
  and whether it worked, was a wrong name or password, or was refused by the lockout; a name
  that is not the web page's shows as "(another name)", never as typed, since it could be a
  password typed in the wrong box);
  the links that lead to no page: how many there are in all, how many are in the pages of each
  folder at the top, and at most 50 of the links themselves, with how many are not shown. The folder with the fewest comes
  first, so a link that someone broke by hand is listed before the many that an import can
  bring in. It says
  "nothing recorded yet" rather than "all is well" when Fipni has no record. Then the
  **tidy-up check**: orphan pages (no other page links to them; a folder where most pages
  are orphans is one row), near copies, stale to-dos,
  sources last checked more than `source_max_age_days` days ago (180 unless you change it;
  sources with no date are not counted), quotes that are not on the page they name, facts written twice and lines on 5 or more pages
  (likely boilerplate), at most 50 of each, each with a code. To hide a warning you have checked and is fine, use **Dismiss** on that row, or run `fipni tidy dismiss CODE` on
  this computer, as the user Fipni runs as; the page says how many are hidden. Viewing still
  changes nothing. Then the AI
  helper: off, or where page text goes; how many pages are counted by meaning and how many
  wait; whether the model reads enough at once to count all of a long page
  ([ai.md](ai.md#long-pages)); and what was sent since Fipni started, with the latest failure.
  With the helper on, pairs of pages that look alike (a
  similarity of 0.9 or more) are among the near copies, marked by meaning. It only shows
  them: what to keep is up to you and the agents. More in [tidy.md](tidy.md).
- **Search:** a box in the top bar finds pages by words, the same search agents use. Matches
  come first, each with a link, the path and a snippet with the matching words highlighted; a
  page that was replaced says so. When the AI helper is on, a **By meaning** section follows,
  with pages close in meaning even if they share none of the words; if the helper cannot be
  asked, the section says so. Search only reads.
- **Token meter:** for the last 30 days, how many characters each agent sent to Fipni and got
  back, per day and in all, with an estimate in tokens (about four characters each). Fipni sees
  only its own traffic: this is what Fipni costs an agent, not everything the agent uses. For an
  agent on MCP it also counts what MCP itself sends (the list of tools, and each answer twice),
  so it can look many times heavier than an agent on REST: the page says so, and
  [api.md](api.md) says why.

The trash is not on the web page; agents have it.

## Logging in

There are two ways in: a one-time link, and a name and password.

### A one-time link

On Fipni's computer, as the user Fipni runs as:

```bash
sudo -u fipni /usr/local/bin/fipni web
```

(If your data is not in the usual place, add `--data FOLDER`; on a test install that runs as
you, `fipni web` is enough.) It prints a link. **Each link works once, for
10 minutes**, and keeps that browser logged in for **30 days**. Then run `fipni web` again.
Treat a link like a password until you have opened it. Fipni must be running: while it is
stopped, `fipni web` makes no link, since another program could be answering at its address.

If Fipni also has a network address ([network.md](network.md)), `fipni web` prints a second
link for it, to open from another computer. The first time, the browser warns about Fipni's
own certificate; that is expected.

The link always works, with or without a password: it is the way back in if you forget the
password.

### A name and password

To choose the web page's name and password, on Fipni's computer, as the user Fipni runs as:

```bash
sudo -u fipni /usr/local/bin/fipni web password --user admin
```

(Put the name you want in place of `admin`.) It asks for the password twice, at least 10 characters (at most 256), and does not show it as
you type. A script can send it on one line to standard input instead, with no space before or
after it. Run it again to change the password; without `--user` it keeps the name. **Setting or
changing the password logs every browser out**, so a password that leaked stops working for
whoever used it, and cancels every one-time link not opened yet. Fipni works while you do this. Only an Argon2id hash of the password is kept, in Fipni's database: a slow hash
that also needs a lot of memory, so that guessing from a copy of the database is slow. The
password is never shown, logged, sent to agents or put in an export. Setting it (`web_password_set`)
and changing it (`web_password_changed`) are in the activity log, without the name.

### First-run setup

Until a password is set, there is also a setup page, `/web/setup`, which needs a one-time link
too. **When you start `fipni serve` in a terminal**, it shows such a link: open it within an
hour, choose a name and a password (twice), and you are logged in. A link from `fipni web` opens
it as well while no password is set: `fipni web` then shows both links, with the same code, and
only one of the two works.

**When Fipni runs as a service**, its output goes to the system log, which an agent running as
you may be able to read; an agent that found a setup link there could set the password before
you. So a service only says that no password is set, and how to set one: `fipni web password`,
or `fipni web` for a link. Once a password is set, the setup page is gone for good, whatever
link is used, every other link made before stops working, and every other browser is logged out:
change the password with `fipni web password` or on the [Settings page](#settings).

**Best of all, run `fipni web password` before you open the first link.** While no password is set,
a browser that a link let in needs none for 10 minutes, also to choose the first one. With a
password already set, there is no such time, and a program that had copied your browser's session
could not use it.

### The login page

With a password set, open `/web/login` on Fipni's address (`http://127.0.0.1:8765/web/login` on
this computer) and bookmark it. Type the name and password. You stay logged in for **30
days**, or until you log out.

**Five wrong tries in 15 minutes lock logging in for 15 minutes**: from that address, and with
that name, whichever address it comes from. While locked, even the right password is refused,
unchecked. That stops anyone from guessing the password. It also means that anyone who can reach
the login page can lock you out for a while: then use a link from `fipni web`, which the lockout
never blocks. The count is kept in memory, so a restart of Fipni clears it. On top of that, ten
wrong tries in a minute from one address make that address wait a minute, and a hundred from all
addresses together make everyone wait. Links are counted apart, so yours works then too.

**Forgot the password?** On Fipni's computer, run `fipni web password` again to choose a new
one, or `fipni web` for a link. The login page says so too.

The form is protected like the rest of the web page: it only takes a POST from this site, and
it carries a token that is also in a cookie only the login page gets (`fipni_login`), so another
site cannot send it for you. A wrong name takes as long to refuse as a wrong password, so the
time does not tell which was wrong.

## Why it works this way

Some agents can run commands as your own user. If the web page needed no login, any of them
could read every page through it, without a key, around the rights on its key, after its key
was revoked or with the kill switch on, and nothing would be logged. A link needs Fipni's data,
which only Fipni's user can open ([own-user.md](own-user.md)), so agents cannot make one. So
does setting the password. **The password is the one way in that an agent could learn**: keep it
in a password manager or your browser, never in a file or a chat an agent can read. An agent's
key never opens the web page.

Making a link (`web_link`), logging in (`web_login`, with how: `link` or `password`), the
first-run setup (`web_setup`), logging out (`web_logout`), logging one device out
(`web_session_ended`) and all of them (`web_logout_all`) are in the activity log (`fipni log`). Only fingerprints of links and sessions are stored, as for
agent keys.

The session is a cookie that scripts cannot read, that other sites' requests do not carry, that
is only sent to addresses under `/web/`, and, over the encrypted address, never without
encryption. **Browsers do not tell ports apart for cookies:** another web server on the same
computer gets the session too, when you open one of its pages under `/web/`, and could read
every page with it until it ends (after 30 days, at a log out, or at a restore). So, in a browser logged in
to Fipni, open no other local web server's pages under `/web/`. A wrong link is refused. After
ten wrong links in a minute from one address, even a good one from there has to wait a minute;
after a hundred from all addresses together, everyone waits. What counts as an address is in
[api.md](api.md), under "Failed attempts at joining"; wrong links, wrong passwords and failed
attempts at joining are counted apart.

A restore ([backups.md](backups.md#restoring)) ends every link and every browser session, and
clears the web password, as it cancels every agent key: an old backup must not bring back a
password you changed since. Run `fipni web` again afterwards, and `fipni web password --user
NAME` to set a password again. A backup holds the password's hash, as it holds the
fingerprints of agent keys.

**Log out** in the top bar ends that browser's session at once: the cookie is cleared, and
replaying it no longer opens the page. It is a POST with the same CSRF check as Dismiss.
To come back, log in on the login page, or run `fipni web` and open the new link.

The **theme** button in the top bar switches between a light look and a dark look. The choice
is a cookie that scripts cannot read. It is a POST with the same CSRF check as Log out, and
it only sends the browser back to a path on this site.

## Signed-in devices

**Signed-in devices**, in the menu, lists every browser logged in now: what it says it is (such
as "Firefox on Linux"), its address, how it logged in (one-time link, password or setup page),
when it logged in, when it was last seen (saved at most once a minute) and when its session
ends. Your own is marked "this device". A browser can say it is anything, so this only helps you
tell your devices apart. A browser that logs in again is on the list once: its old session ends.
Sessions from before this list existed show "-" for what was not kept.

**Log out** on a row ends that browser's session at once; on your own row it is the same as Log
out in the top bar. **Log out all devices** ends every session, yours too, and cancels every
one-time link not opened yet. Both are a POST with the same CSRF check as Log out. If you find a browser you do not know, log it out and change the
password on the [Settings page](#settings) or with `fipni web password`: both log out every other browser too.

## Settings

**Settings**, in the menu, shows every setting of `config.json` in plain words, with its name there
beside it. A setting that is not at its default is marked **Changed from default**, with the default
and a **Reset to default** button. A change is saved in `config.json` and **counts at once, without a
restart**; whatever else is in that file stays as it is. If a setting is in it twice, such as once with
capitals, nothing is saved until you take one of them out. If the file cannot be written, nothing
changes.

**Three settings are saved in one click:** the folder depth warning, and when a source is old and a
to-do stale. **The others ask for the web password each time**, also to reset them: what waits for
your OK, the kill switch, the runaway brake, backups, the AI helper and the trusted proxies. Another
program on your computer might copy your browser's session; it does not know the password. Wrong
passwords count together with those on the login page, with the same lockout, and are on the health
page. While no password is set, a browser that a one-time link let in can save these for 10 minutes
after you open the link; after that, set a password, or open a new link.

**Four settings are only shown:** `listen`, `network_listen`, `network_names` and `backup_dir`. A
mistake in one of them could cut off this page and every agent, or leave you without backups. Change
them in `config.json`, then restart Fipni.

If you edit `config.json` by hand, or `fipni setup apply` does, while Fipni runs, that counts from
the next start; until then the page shows both values. If the file has a mistake, the page says so
and saves nothing over it.

**Web password**, at the end, changes the name and password of the login page. It asks for the
password there is and for the new one twice. This browser stays logged in; every other one is logged
out, and one-time links not opened yet stop working, as with `fipni web password`. If you forgot the
password, use that command. With no password set, a browser fresh from a one-time link can choose the
first one here.

**Backup now** and **Download ZIP** are under Backups. The first makes a backup right away, like
`fipni backup` ([backups.md](backups.md)). The second sends the latest backup in the backup folder to
your browser, and each download is in the activity log (`backup_downloaded`). All of it is checked
first, and a damaged one is not sent; a file dated in the future does not count as the latest. **Both
ask for the web password.** The file that is sent holds every page with all its versions, and the trash. And Fipni never
removes a backup made this way by itself, so a program that had copied your browser's session could
otherwise fill the disk.

**Test AI connection**, under AI helper, asks the saved model at the saved address one question, as a
search does, and says how long the answer took or what went wrong. It sends one fixed sentence, no
text of your pages.

Agents have no way to this page: a key never opens it, and no REST or MCP call changes a setting. The
activity log gets the names of the settings that changed (`settings_changed`), never their values.
Fipni keeps no key or password in its settings, so there is none to show.

## Behind a reverse proxy

If you put a reverse proxy (such as Caddy or nginx) in front of Fipni, every browser seems to
come from the proxy's address. To let Fipni see each browser's own address, for the login
lockout and the list of signed-in devices, put the proxy's own address in `trusted_proxies`, on the
[Settings page](#settings) or in `config.json`:

```json
{ "trusted_proxies": ["127.0.0.1"] }
```

Only a request that comes straight from a listed proxy may say which browser it carries, in
`X-Forwarded-For` (read from the right, the first address that is not a listed proxy) or
`X-Real-IP`. From anywhere else those headers are ignored, so a browser cannot claim another
address to get round the lockout. The list is empty unless you set it, and `fipni setup` never
changes it. An entry can be a range, such as `10.0.0.8/30`, but list only proxies you run, **the
proxy's own address and not your whole network**: any program or browser at a listed address
could claim to be any other. A range of every address there is, `0.0.0.0/0` or `::/0`, is refused.

**When the proxy speaks HTTPS to your browser**, it also has to say so, in `X-Forwarded-Proto: https`.
From a listed proxy, and only from one, Fipni then marks its cookies `Secure`, so the browser never
sends them without encryption, and takes a form only from the `https` page. If the header holds
several values, the last one counts. **The proxy must write this header itself, over whatever the
browser sent, and never pass the browser's own on**: Fipni takes the proxy's word for it. Caddy does
that by itself, and so do the nginx lines below.

**With nginx**, add these three lines next to `proxy_pass`:

```nginx
proxy_set_header Host $host;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
proxy_set_header X-Forwarded-Proto $scheme;
```

Without the first, nginx puts its own name for Fipni in place of the address your browser asked
for, and Fipni refuses the login form as coming from another page. If you open nginx at a port
other than 80 or 443, write `$http_host` instead of `$host`, which leaves the port out. The
second passes on the browser's address, and the third whether its connection is encrypted; nginx
does neither by itself.
