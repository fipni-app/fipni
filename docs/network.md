# Agents on other computers

By default only agents on Fipni's own computer can connect. You can add a **second address for
other computers**. It is always encrypted (HTTPS), and there is no setting to turn that off.
It works on a home or office network, and over a private network such as Tailscale. It needs
no internet. The local address `http://127.0.0.1:8765` stays as it is. If you already run Nginx, Caddy or
Tailscale Serve, that can do it instead: [reverse-proxy.md](reverse-proxy.md).

> ⚠️ **Know what a key allows.** Any agent whose key has the right `pages-read`, as it has unless you chose otherwise, can read **every** page. Changing
> another agent's page waits for your approval (by default; see the README). Give keys only to
> agents, and computers, you trust with that.

> ⚠️ **If an agent can also run commands on Fipni's computer** (SSH, a remote shell) as Fipni's
> user or an administrator, keys and approvals do not hold it back: it can change the data or
> run `fipni` commands itself. Run Fipni under its own user: [own-user.md](own-user.md).

## 1. Turn it on (on Fipni's computer)

Add to `config.json` in the data folder, with your own values (or use the wizard, which lists this
computer's addresses: `fipni setup apply --network-listen ... --network-names ...`, [setup.md](setup.md)):

```json
{
  "network_listen": "PRIVATE-ADDRESS:8766",
  "network_names": ["HOST-NAME"]
}
```

- `PRIVATE-ADDRESS`: one private address of this computer. For Tailscale, the command
  `tailscale ip -4` shows it. Public addresses are refused. For a computer whose address changes, or
  that is on several networks: [any IP](#any-ip), below.
- `HOST-NAME` (optional): the name other computers use for this one, in small letters. Add
  every name you will use now: **changing names means a new certificate.** A private address may stand
  here too. That is for [a container](docker.md), where Fipni cannot see this computer's own address; elsewhere Fipni puts
  the addresses in the certificate by itself.

A computer that can only reach this one **by name** needs that name in `network_names`.

To make the certificate and see what it covers **without starting the server** or opening any
port:

```bash
fipni cert --data FOLDER
```

Then start (or restart) `fipni serve`. It shows the encrypted address and the path of
`cert.pem`.

If that one address is not available when Fipni starts (for example, Tailscale is not up yet), Fipni
**does not start** and says why.

### Any IP

With `"network_listen": "0.0.0.0:8766"`, Fipni listens on **every IPv4 address this computer has,
also ones it gets later**. That is for a computer whose address changes, one that is on several
networks at once (home and Tailscale), or a container. It is off unless you choose it, and encrypted
like the rest. **If one address is enough, use one**: it keeps Fipni to that network.

> ⚠️ **Everyone on each network this computer joins can then reach Fipni**, a café's Wi-Fi included.
> They still need a key or the web password.

**The internet stays out.** Fipni hangs up on every connection that arrives at a public address of
this computer, or comes from one, before it reads a byte: whoever is there does not even get the
certificate. If this computer has a public IPv4 address, Fipni warns you when it starts. The port
still looks open from the internet; a firewall can close it. Two things Fipni cannot see:

- **Something in between that hides who is calling.** Some routers, VPNs and container programs pass
  connections on under a private address of their own ([docker.md](docker.md)). So never forward this port
  from the internet.
- **Neighbours with your internet provider.** Some, mostly mobile ones, give their customers addresses
  from the range that Tailscale uses too (`100.64.0.0` to `100.127.255.255`). Those count as private.

**The certificate** covers `network_names`, this computer itself (`127.0.0.1` and `localhost`) and the
private IPv4 addresses it has **when the certificate is made** (not those of a network connection that is
turned off). Whoever can connect can read them in it.
So first join the networks you will use, and give a name if you can: a name goes on working when an
address changes. If an address changes later, Fipni still starts and says which one the certificate does
not cover; `fipni cert` says so too. Programs that connect there get a certificate error, while names and
the other addresses go on working. To cover it, [replace the certificate](#the-certificate).

- **From one address to any IP:** the certificate you have stays, so the other computers notice nothing. It
  does not cover `127.0.0.1` and `localhost`, and Fipni says so: on this computer, go on using
  `http://127.0.0.1:8765`.
- **No network and no name yet:** there is nothing to put in a certificate, so Fipni does not start
  until there is.
- **IPv4 only.** `[::]`, every IPv6 address, is refused, because most computers have a public one. A
  program that finds both under one name goes on to IPv4 by itself. For IPv6, give one private
  address, such as `[fd00::5]:8766`.

## The quick way: one command

With the `fipni` program on the other computer, `fipni connect` does steps 2 to 5:

1. On Fipni's computer: `fipni invite bot-name`. Under the code it prints the command for another computer:

   ```bash
   fipni connect --url https://HOST-NAME:8766 --fingerprint 64-SIGNS --save ~/bot-name.key
   ```

2. Type it on the other computer, and paste the code when asked. It saves the certificate and the key, tries
   them, and prints what to give to the agent's program ([connect.md](connect.md#in-one-command)).

**The fingerprint** stands for the certificate: no other one has the same. `fipni connect` fetches the
certificate from the address and refuses every other, before it sends anything, so nothing has to be copied. The
fingerprint is not secret, but like the code it must come from your own Fipni: send both by a way that you trust.
`fipni cert` shows it too.

The steps below do the same by hand, for a computer without the `fipni` program, or if something does not work.

## 2. Give the other computer the certificate

Copy `cert.pem` from the `tls` folder in the data folder, for example as `fipni-cert.pem`. It
is **not secret**, but it must arrive unaltered, by a route you trust. Never copy `key.pem`.

## 3. Test the connection (no key needed)

On the other computer:

```bash
curl -sS --cacert fipni-cert.pem -w '  [%{http_code}]\n' https://HOST-NAME:8766/api/v1/pages
```

**Success is `[401]`** with a message that the key is missing. It means the computer reached
Fipni and trusts it.

| What you see | Likely cause |
|---|---|
| It hangs, or "connection timed out" | A firewall on Fipni's computer, or private network access rules, block the port |
| "Connection refused" | Fipni is not running with `network_listen`, or the address or port is wrong |
| "Connection reset by peer" | With [any IP](#any-ip): one of the two addresses is public. Fipni's messages name both, at most once an hour |
| A certificate error | Wrong `fipni-cert.pem`, or the name in the address is not in `network_names`, or the address is newer than the certificate: `fipni cert` lists what it covers |
| "Could not resolve host" | The name is unknown there; use the address instead |

Tailscale running in "userspace networking" mode, common in containers and some cloud
machines, only lets programs connect out through its proxy setting. See Tailscale's
documentation for that machine.

## 4. Invite each agent

**One invite and one key for each agent**, even for several agents on one computer. That is
how Fipni knows who did what.

On Fipni's computer: `fipni invite bot-name` (add `--data FOLDER` before the name if needed).
The code works once, for 24 hours.

On the other computer, **with the `fipni` program** ([one command](#the-quick-way-one-command) does it all; this
gets only the key):

```bash
fipni join --url https://HOST-NAME:8766 --ca fipni-cert.pem --save bot-name.key
```

**Or with only `curl` and `python3`** (bash shell). The key goes straight into a file only you
can read, and is not shown:

```bash
if [ -e bot-name.key ]; then echo "bot-name.key already exists"; else
  read -rsp 'Invite code: ' CODE; echo
  printf '{"code":"%s"}' "$CODE" |
    curl -sS --cacert fipni-cert.pem --data-binary @- https://HOST-NAME:8766/api/v1/join |
    (umask 077; python3 -c 'import sys,json
r=json.load(sys.stdin)
if "key" not in r: sys.exit("refused: "+r["error"]["message"])
open("bot-name.key","x").write(r["key"]+"\n"); print("joined as",r["agent"])')
  unset CODE
fi
```

Keep key files out of chats, shared folders and code repositories.

## 5. Use it

Agents that speak MCP connect to `https://HOST-NAME:8766/mcp` with the header
`Authorization: Bearer <key>` and must trust `fipni-cert.pem`: see [connect.md](connect.md).
Anything else that can make HTTPS requests can use the [REST API](api.md). For example:

```bash
curl -sS --cacert fipni-cert.pem -H @<(printf 'Authorization: Bearer %s' "$(cat bot-name.key)") \
  https://HOST-NAME:8766/api/v1/agents
```

## The certificate

Fipni makes it itself the first time, for 10 years. It can vouch for nothing but this Fipni: it
is marked as unable to sign other certificates. Fipni never replaces it by itself, and warns at
start when fewer than 90 days remain.

**To replace it** (new names or address, expiry, or a leaked `key.pem`): stop Fipni, move the
`tls` folder out of the data folder, start Fipni, and give every computer the new `cert.pem`.
The agents keep their keys; a program that is running has to be started again to read the new file.
With `fipni connect`: on the agent's computer, move the old `fipni-cert.pem` aside and run it again with the new
fingerprint, which `fipni cert` shows. It asks for no code.

**Backups do not include the certificate or its key.** After restoring, Fipni makes a new one,
and every agent needs it, along with a new invite.

### On a Mac

**The Mac's own `python3` and `openssl`** (the ones in `/usr/bin`) refuse every certificate that
Fipni made before 2026-12-22, even when they are given the right `cert.pem`: Python says
`CERTIFICATE_VERIFY_FAILED`. Those certificates have a line, "Key Usage", that these two programs
object to. Fipni now leaves it out. To see which kind you have:

```bash
openssl x509 -in fipni-cert.pem -noout -text | grep -A1 'X509v3 Key Usage'
```

If it prints `Digital Signature`, it is the old kind. If it prints nothing, it is the new one.

**Upgrading Fipni does not change the certificate you have.** The old kind works everywhere else:
Claude Code, `curl` and Homebrew's Python take it. If you need the Mac's own `python3` or
`openssl`, replace it as above. Otherwise there is nothing to do.

**Safari**, and other apps that use the Mac's own list of trusted certificates, take no server
certificate that lasts more than 825 days ([Apple's rules](https://support.apple.com/103769)),
and Fipni's lasts 10 years. Adding it to the Mac's keychain should not help. We have not tried
Safari: if it does not let you in to the web page, use another browser.

**If `key.pem` may have leaked, replace the certificate at once.** The programs under "Tested"
refuse a certificate that someone else signed with that key. From reading their code, the Mac's
own `python3` and `openssl` probably do not check this.

## Tested

On 2026-12-01, **on one computer, through its internal address**: Claude Code 2.1.333 (MCP),
curl 8.18.0, Python 3.14.10 with strict certificate checks and OpenSSL 3.5.9 accepted the
certificate only when given it.

On 2026-12-01, **from a second computer over Tailscale, by host name** (step 3 above): the
other computer's agent reported `[401]` with Fipni's "key is missing" message when given
`cert.pem`, and a refused connection without it. The certificate's fingerprint matched on
both computers. The same two results were repeated on Fipni's computer.

On 2026-12-02, **a test agent, on its own computer,** joined with an invite (step 4) and used its
key over the REST API (step 5); its actions are in the activity log under its own name. That
the requests came from its computer rests on its report: Fipni does not log addresses.

On 2026-12-22, **on one computer, with the certificate that Fipni makes now**: Claude Code 2.1.355
(MCP) connected when given it. It refused the server without it, and refused a certificate signed
with Fipni's stolen key. curl 8.18.0, Python 3.14.10 with strict certificate checks, OpenSSL 3.5.9
and Node 22.22.2 did the same; on Linux, Fipni's tests ask these four again at every change.

On 2026-12-22, **any IP, on one computer, with containers as the other devices**, each on a network of
its own: devices on two private networks joined and used REST and MCP, by address and by name.
Connections from a public address, to a public address, and from a public address to the private one (as
when a router passes them on) were all reset without an answer or a certificate. After the computer
moved to another network, the same certificate worked by name.

On 2026-12-23, **`fipni connect` on one computer**, with the fingerprint: Claude Code 2.1.357, Codex 0.179.0,
Grok Build 1.0.116 and OpenCode 2.6.6 connected with what it printed, and refused the server without the
certificate. `fipni connect` refused a server with another certificate, and sent it nothing.

**The Mac's own programs** are asked on GitHub's Mac once a week, by hand, and for a version's tag: its `python3` and
`openssl` must take the certificate made now and refuse an old one, and its `curl` must take both.
[The results are here](https://github.com/fipni-app/fipni/actions/workflows/macos.yml): open a
run, then "check", then the step "the Mac's own programs and the certificate".

**Not tested yet:** MCP, and `fipni connect`, from another computer; Safari; Windows clients.
