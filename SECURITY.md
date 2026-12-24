# Security

Fipni is an early preview. Security fixes go only into the newest code on `main`, and so into the
next version: older versions do not get them.

## Reporting a security hole

Please **do not** open a public issue, pull request or discussion about it.

Report it privately through GitHub: on the repository's **Security** tab, choose **Report a
vulnerability** (<https://github.com/fipni-app/fipni/security/advisories/new>). Only the
maintainers can see the report.

It helps to include:

- what someone could do with it, and who that someone is (an agent with a key, a person on the
  network, another user of the computer);
- the steps, or a short script, that show it;
- the Fipni you tried (`fipni version`; built from the source, also the commit: `git rev-parse HEAD`) and your system.

Use made-up data only: never a real key, password or someone's real pages.

Fipni is looked after in spare time, so an answer may take some days. You will hear when a
fix is on `main`, and you will be credited in the advisory if you would like to be.

## What counts

- Getting past Fipni's own locks: a key doing more than its rights allow, a change that should
  wait for a person's approval but does not, getting round the kill switch, or reading a
  secret without being allowed to.
- The REST API and MCP behaving differently where permissions are concerned.
- The web page changing anything other than what its buttons (Dismiss, Unpause, Log out, those on
  Signed-in devices and on Settings, and the theme) do for the signed-in person, changing
  without the web password what asks for it, or opening without a one-time
  link or the web page's name and password.
- A backup that, when checked or restored, writes outside its folder or brings back something
  it should not.
- A key, invite code or secret value showing up in a log, a backup or a reply.

## What does not count on its own

- Anything that needs the rights of the operating-system user Fipni runs as, or administrator
  rights. Approvals and secrets only protect anything when Fipni runs under its own user and
  agents cannot act as that user: see [docs/own-user.md](docs/own-user.md), "What this does not
  protect against".
- The optional AI helper sending page text to the model server you set in `ai_url`: that is
  what it does, as [docs/ai.md](docs/ai.md) explains.
