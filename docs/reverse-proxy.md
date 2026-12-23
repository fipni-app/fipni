# Behind a reverse proxy: Nginx, Caddy or Tailscale Serve

A **reverse proxy** is a program that stands in front of Fipni. Browsers and agents talk to the
proxy, and it passes their requests on. **You do not need one**: Fipni has an encrypted address of
its own ([network.md](network.md)). A proxy can give you a plain name such as
`https://wiki.example.com`, and a certificate that your computers already trust, so that agents need
no `fipni-cert.pem`.

> ⚠️ **Keep Fipni on a private network**: at home, in an office, or on Tailscale. Do not let the
> internet reach the proxy, and do not use Tailscale **Funnel**, which does exactly that.

## 1. Tell Fipni about the proxy

In the three guides below, the proxy runs **on Fipni's own computer** and reaches Fipni at
`http://127.0.0.1:8765`. That part is not encrypted, but it never leaves the computer. (A proxy on
another computer: [section 5](#5-a-proxy-on-another-computer).)

Put the proxy's address in `trusted_proxies`, on the [Settings page](web.md#settings), where it
counts at once, or in `config.json`, and then restart Fipni:

```json
{ "trusted_proxies": ["127.0.0.1"] }
```

| Through the proxy | Not listed | Listed |
|---|---|---|
| MCP | **refused** (`403`) | works |
| REST, and `fipni join` | works | works |
| Web page | works, but all browsers count as one address, and the cookies are not `Secure` | Fipni sees each browser's own address, and the cookies are `Secure` |

**If you logged in through the proxy before you listed it**, use **Log out all devices** once and
log in again: only a new cookie is marked `Secure`.

**What you allow with it.** `127.0.0.1` is every program on that computer, not only the proxy, and
Fipni takes the word of a listed address for where a browser is ([web.md](web.md#behind-a-reverse-proxy)).
Nothing gets in without its key or your web login. And a web page that points a name of its own at
your computer still cannot use MCP: Fipni refuses what a web page sends there, at every address and
through every proxy.

**Give Fipni a name of its own**, such as `wiki.example.com`. Under a folder, such as
`example.com/fipni/`, the web page does not work: its links start at the top. Your other computers
have to find that name: in your router's or network's DNS, or in each computer's `hosts` file.

## 2. Nginx

You need a certificate for the name, from wherever you get yours. Put this in a file of its own, such
as `/etc/nginx/conf.d/fipni.conf`, with your own name and files, and for `192.168.1.20` **the private
address of this computer** that the others will use:

```nginx
server {
    listen 192.168.1.20:443 ssl;
    server_name wiki.example.com;
    ssl_certificate     /etc/ssl/wiki.example.com.crt;
    ssl_certificate_key /etc/ssl/wiki.example.com.key;

    access_log off;
    client_max_body_size 7m;

    location / {
        proxy_pass http://127.0.0.1:8765;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

Check it, and load it:

```bash
sudo nginx -t
sudo systemctl reload nginx
```

**Leave none of these lines out.** Nginx does none of it by itself, and the two `X-Forwarded` headers it
would pass on just as the browser wrote them:

- **The address in `listen`** keeps the proxy on your private network. With only `443` there, Nginx
  answers at every address this computer has, a public one too. **If Nginx has other sites**, give
  their `listen` lines the same address: Nginx now takes whatever comes to it for one of the sites
  that name it, and the others would show Fipni. Nginx does not start while the address is not there,
  such as Tailscale's before Tailscale is up.
- **`access_log off`**: a one-time link has its code in the address, and Nginx writes down every
  address it is asked for. Whoever reads that file could use a link before you do.
- **`Host`** passes on the name that was asked for. Without it Nginx puts its own name for Fipni
  there, and Fipni refuses the login form as coming from another page. If you open Nginx at a port
  other than 443, write `$http_host` instead of `$host`, which leaves the port out.
- **`X-Forwarded-For`** passes on the browser's address, for the login lockout and the list of
  signed-in devices. Without it a browser could claim any address, and get round the lockout.
- **`X-Forwarded-Proto`** says whether the browser's connection is encrypted.
- **`client_max_body_size`**: Nginx refuses anything over 1 MB (`413`). A page may hold 1 MB of text,
  and it takes more room on its way.

## 3. Caddy

Caddy passes on the name and the two `X-Forwarded` headers by itself, and keeps no list of what was
asked for unless you add `log`: leave that out here. In the `Caddyfile`, with your own name and private
address:

```caddyfile
wiki.example.com {
    bind 192.168.1.20
    reverse_proxy 127.0.0.1:8765
}
```

With only this, Caddy asks a public service for a certificate, which normally has to reach your Caddy
from the internet. **On a private network, let Caddy make the certificate itself:**

```caddyfile
wiki.example.com {
    bind 192.168.1.20
    tls internal
    reverse_proxy 127.0.0.1:8765
}
```

**The `bind` line** keeps the proxy on your private network. Without it, Caddy answers at every address
this computer has, a public one too. If Caddy has other sites, they need the same line to go on
answering at that address.

Then load it, for example with `sudo systemctl reload caddy`. Your computers do not know Caddy's own
certificates, so agents need Caddy's **root certificate**: `pki/authorities/local/root.crt` in Caddy's
data folder (often `/var/lib/caddy/.local/share/caddy`). It is not secret, but it must arrive
unaltered. **Never copy the `root.key` next to it.** Use the file wherever [network.md](network.md) and
[connect.md](connect.md) say `fipni-cert.pem`. Whoever holds `root.key` can pose as any website to a
program that trusts this file, so give it to the agents that need it, and not to a whole computer.

## 4. Tailscale Serve

[Tailscale Serve](https://tailscale.com/kb/1312/serve) is a reverse proxy that is part of Tailscale.
Only devices on your tailnet reach it, as far as your access rules let them. Its certificate is one that
every computer already trusts, so agents need no file.

On Fipni's computer, with `127.0.0.1` in `trusted_proxies`:

```bash
tailscale serve --bg 8765
```

It prints the address, such as `https://COMPUTER.TAILNET.ts.net/`. The first time, it may ask you to
turn on HTTPS certificates for your tailnet. On Linux it may need `sudo`. `--bg` keeps it on, also
after a restart.

> ⚠️ **The computer's name becomes public.** Every such certificate is written in a public list that
> anyone can read, with the names of the computer and of the tailnet. Only the names: Fipni itself
> stays out of reach. Rename the computer first if its name says too much.

To see what is served, and to turn it off:

```bash
tailscale serve status
tailscale serve --https=443 off
```

If something else already uses port 443 there, choose another:
`tailscale serve --bg --https=8443 8765`. The address then ends in `:8443`.

## 5. A proxy on another computer

Then the proxy cannot use `127.0.0.1`. Turn on Fipni's encrypted address, with a `HOST-NAME` in
`network_names`, and copy `cert.pem` to the proxy's computer as `fipni-cert.pem`
([network.md](network.md), steps 1 and 2). In `trusted_proxies`, put **the address of the proxy's
computer**. MCP works there without that too, because this address asks for no name; the web page needs
it, for the reasons in the table above.

In both, `192.168.1.20` is now a private address of the **proxy's** computer. **With Nginx**, use the same
file as above with this in place of its `location` part:

```nginx
    location / {
        proxy_pass https://PRIVATE-ADDRESS:8766;
        proxy_ssl_trusted_certificate /etc/ssl/fipni-cert.pem;
        proxy_ssl_verify on;
        proxy_ssl_name HOST-NAME;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
```

**Leave out neither `proxy_ssl_verify on` nor `proxy_ssl_name`.** Without the first, Nginx does not
check that it is talking to Fipni, and says nothing about it. Without the second it looks for the
number in the certificate, does not find it there as a name, and answers `502`.

**With Caddy:**

```caddyfile
wiki.example.com {
    bind 192.168.1.20
    reverse_proxy https://PRIVATE-ADDRESS:8766 {
        header_up Host {hostport}
        transport http {
            tls_trust_pool file /etc/ssl/fipni-cert.pem
        }
    }
}
```

`header_up Host` is needed here: to an encrypted address, Caddy sends that address as the name.

**A proxy in a container** is like one on another computer: in there, `127.0.0.1` is the container
itself, unless it shares the computer's network (`--network host`).

## 6. Test it

From another computer, without a key:

```bash
curl -sS -w '  [%{http_code}]\n' https://wiki.example.com/api/v1/pages
```

If the certificate comes from Caddy itself or from an authority of your own, add `--cacert FILE`.
**Success is `[401]`** with a message that the key is missing. Then connect the agent through the
proxy, with the code from `fipni invite`; `--ca FILE` goes with it in the same cases:

```bash
fipni connect --url https://wiki.example.com --save ~/bot-name.key
```

The command that `fipni invite` prints has Fipni's own address, not the proxy's: use this one, without its
`--fingerprint`. It tries REST and MCP, and shows Fipni's reason when the proxy is not in `trusted_proxies`. What it
prints for the agent's program is explained in [connect.md](connect.md#in-one-command).

Agents that speak MCP connect to `https://wiki.example.com/mcp` ([connect.md](connect.md)). Everything
that comes through one proxy counts as one address when joining fails too often
([api.md](api.md)).

| What you see | Likely cause |
|---|---|
| MCP says `403`, "MCP was asked for as ...". Claude Code says only that Fipni rejected its `Authorization` header with HTTP 403 | The proxy's address is not in `trusted_proxies`, or not the one it really comes from. The key is fine |
| MCP says `403`, "a web page asked for MCP" | The request has an `Origin` header, which browsers add to what a page sends. Only agents may use MCP |
| `413` when saving a long page | `client_max_body_size` is missing in Nginx |
| `502` | Fipni is not running, or the proxy cannot reach it or does not trust its certificate: look in the proxy's log. On Fedora and Red Hat, SELinux may stop Nginx: `sudo setsebool -P httpd_can_network_connect 1` |
| Another site on the same Nginx shows Fipni, or on the same Caddy no longer answers | It needs the same address in its `listen` or `bind` line |
| The login form is refused as coming from another page | The `Host` line is missing, or `$http_host` is needed for another port |
| Every browser has the same address in the list of devices | The proxy is not in `trusted_proxies`, or the `X-Forwarded-For` line is missing |

## Tested

On 2026-12-22, with **Nginx 1.30.9 and Caddy 2.11.9** in containers on one computer, with the settings
printed above: the proxy on Fipni's own computer and on another one, listed and not listed, and Caddy
with a certificate of its own. Through each, `fipni join`, REST, MCP and the web login did what the
table in section 1 says, and a page of 1 MB was saved. Refused were: MCP through a proxy that is not
listed, also when the request claimed to come from a listed one; MCP for a web page under another name,
with a key and all; and a login form from another page. **Claude Code 2.1.355** used MCP through both.

**Not tried yet: Tailscale Serve.** From its source code (versions 1.60 to 1.106), it passes on the name,
comes from `127.0.0.1`, and writes the `X-Forwarded` headers itself, which is all that Fipni needs.
