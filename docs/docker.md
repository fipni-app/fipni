# Fipni in Docker

Docker runs a program in a box of its own, a **container**. Fipni's image (what a container is
started from) holds the Fipni program, its license texts and nothing else. It is for Intel and AMD
computers and for 64-bit ARM ones, such as a Raspberry Pi or a Mac with Apple silicon. **With Podman**,
type `podman` for `docker` and `podman-compose` for `docker compose`.

Fipni in a container is reached **only encrypted** (HTTPS), also from the same computer. So every agent
needs Fipni's certificate, `cert.pem` (step 3).

> ⚠️ **Never forward Fipni's port from the internet.** Outside a container Fipni can hang up on the internet
> by itself. In one it often cannot tell: many container programs pass every connection on under a private
> address of their own. Only a key or the web password would then stand in the way.

> ⚠️ **Whoever can run `docker` commands on this computer can approve changes and read every secret:**
> `docker exec fipni fipni approve 12` is all it takes. [Who can approve](#who-can-approve), below, says when
> your agents are among them.

## 1. Get the image

Docker gets the ready-made image, `ghcr.io/fipni-app/fipni`, by itself in step 2. All you need is the file
`docker-compose.yml`, in a folder of its own:

```bash
mkdir fipni
cd fipni
curl --proto '=https' -fsSLO https://raw.githubusercontent.com/fipni-app/fipni/main/docker-compose.yml
```

**Or build the image yourself,** in place of those three lines. It takes a minute or two and needs no Go:

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
docker build -t ghcr.io/fipni-app/fipni .
```

Everything below is typed in that folder, where `docker-compose.yml` is. In that file, set `FIPNI_LANG` (`en` or
`es`) and `TZ`, your time zone, such as `Europe/Madrid`; otherwise Fipni shows its times in UTC.

## 2. The setup command, once

A new Fipni lets in only its own computer. Here that is the container, so **nothing can connect until you
run this**:

```bash
docker compose run --rm fipni setup apply --network-listen 0.0.0.0:8766 --network-names localhost
```

Success: `Saved in /data/fipni/config.json`. `0.0.0.0` means every address *of the container*, and Fipni's warning about
[any IP](network.md#any-ip) is about that. Who can really connect is decided by the `ports` line in
`docker-compose.yml`: only this computer, until you change it.

**If other computers will connect, name this computer now**, as they will call it: names, private
addresses or both. They go into the certificate, and adding one later means a new certificate:

```bash
docker compose run --rm fipni setup apply --network-listen 0.0.0.0:8766 --network-names localhost,mypc,192.168.1.20
```

The other questions of the setup wizard ([setup.md](setup.md)) work the same way. Leave `backup_dir` as it is: anywhere
else, the backups would be lost with the container.

## 3. Start it

```bash
docker compose up -d
```

Give it a few seconds: Fipni makes its certificate when it starts. Then copy that out and try the connection:

```bash
docker cp fipni:/data/fipni/tls/cert.pem - | tar -xO > fipni-cert.pem
curl -sS --cacert fipni-cert.pem -w '  [%{http_code}]\n' https://localhost:8766/api/v1/pages
```

**Success is `[401]`** with a message that the key is missing. The first line ends that way so that the file
is yours even if you need `sudo docker`.

Then choose the web page's name and password, and invite each agent:

```bash
docker exec -it fipni fipni web password --user admin
docker exec -it fipni fipni invite bot-name
```

The web page is at `https://localhost:8766/web/login`. The browser warns about Fipni's own certificate the first
time; that is expected.

**An agent on this computer:** with the `fipni` program here too, type the second command that the invite prints, the
one with `https://` and `--fingerprint` ([connect.md](connect.md#in-one-command)). The first one is of use only inside the
container. The second has the first name that you gave besides `localhost`, for another computer: on this one, put
`localhost` in its place. Without the program, agents use `https://localhost:8766` with `fipni-cert.pem`: [network.md](network.md#4-invite-each-agent), from step 4.

**Of the addresses Fipni prints, use those with `https://` and a name you gave.** `http://127.0.0.1:8765` and the
container's own address, such as `172.18.0.2`, are of use only inside.

## Other computers

Add a line to `ports` in `docker-compose.yml`, with **one private address of this computer**, and run
`docker compose up -d` again:

```yaml
    ports:
      - "127.0.0.1:8766:8766"
      - "192.168.1.20:8766:8766"
```

For Tailscale, add a line with that address too. The names and addresses must be in the certificate (step 2).

- **Never leave the address out** (`8766:8766`). That opens the port on every network this computer joins, and to
  the internet if it has a public address.
- **Do not count on a firewall such as `ufw` or `firewalld`.** Docker opens its ports
  [ahead of their rules](https://docs.docker.com/engine/network/packet-filtering-firewalls/). The address in the
  `ports` line is what keeps others out.
- **If the address is not there** when the container starts (Tailscale is not up yet, or the router gave this
  computer another one), the container does not start.

A reverse proxy goes in front of the encrypted address: [reverse-proxy.md](reverse-proxy.md), section 5.
**Look twice before you list its address in `trusted_proxies`.** Whatever comes in through the `ports` line can
reach Fipni from one address of Docker's own, such as `172.18.0.1`, whoever sent it. With that one listed, everyone
who reaches the port counts as the proxy, can claim to be at any address, and so gets round the login lockout. List it only
if the `ports` line has nothing but `127.0.0.1`, so that only programs on this computer get there. A proxy in a container
on the same Docker network has an address of its own, and that one you can list.

## Fipni's commands

| Kind | How |
|---|---|
| Most of them | `docker exec -it fipni fipni COMMAND`, such as `docker exec -it fipni fipni approvals` |
| Those that need Fipni stopped, such as `reindex`, `redact`, `export` and `restore` | `docker compose stop`, then `docker compose run --rm fipni COMMAND`, then `docker compose up -d` |

Fipni's own messages know nothing of Docker: where one says `fipni invite NAME`, type
`docker exec -it fipni fipni invite NAME`, and to restart Fipni, `docker compose restart`.

`fipni run` is of no use here: it starts another program, and there is none in the image. Agents can still get
secrets with their own key ([secrets.md](secrets.md)).

## Who can approve

Approvals, the kill switch and secrets protect you only from agents that **cannot** run `docker` commands on the
container:

| How the container runs | An agent that can run commands as you |
|---|---|
| Docker on Linux, your account not in the `docker` group, `sudo` asks for a password | **cannot** approve |
| Docker on Linux, your account in the `docker` group | can approve |
| Docker on Linux without the administrator ("rootless"), under your own account | can approve |
| Docker Desktop (Mac, Windows) | can approve |
| Podman under your own account | can approve |
| Podman with `sudo`, which asks for a password | **cannot** approve |

**Fipni cannot see which of these it is, so it gives no warning.** Where the answer is "can approve", treat approvals
as good manners, not as a lock; or give Fipni a user of its own without a container ([own-user.md](own-user.md)).
Agents that only have a key, on this computer or another, are always held to it.

Inside, Fipni runs as a user of its own (number 65532) without any of the administrator's powers, and can write
only to its volume.

## The volume

Everything Fipni keeps is on one volume (Docker's own storage), `fipni_data`: the data in `/data/fipni`, and the
backups in `/data/fipni-backups`. It survives a restart, a new container and `docker compose down`.
**`docker compose down -v` deletes it for good, the backups too.** So copy the backups off this computer now and then:

```bash
docker exec -it fipni fipni backup
docker cp fipni:/data/fipni-backups .
```

There is no shell in the image. To move or edit a file on the volume, borrow one from a small image, `busybox`,
while Fipni is stopped. **Keep `--user 65532:65532` in those commands:** it is Fipni's own user. A file that the
administrator copies or makes there is one that Fipni may not be able to open, and then it does not start.

**A new certificate** (new names or addresses, or a leaked `key.pem`). Every computer then needs the new `cert.pem`:

```bash
docker compose stop
docker run --rm --user 65532:65532 -v fipni_data:/data docker.io/library/busybox mv /data/fipni/tls /data/tls-old
docker compose run --rm fipni setup apply --network-names localhost,mypc,192.168.1.20
docker compose up -d
```

**Restoring a backup** ([backups.md](backups.md#restoring) says what comes back and what does not). `FILE.zip` is a name
from the list that the second line prints:

```bash
docker compose stop
docker compose run --rm fipni backups
docker run --rm --user 65532:65532 -v fipni_data:/data docker.io/library/busybox mv /data/fipni /data/fipni-old
docker compose run --rm fipni restore /data/fipni-backups/FILE.zip
docker compose up -d
```

A backup holds neither the certificate nor the keys: copy the new `cert.pem` out again (step 3), and invite each agent
again. If nothing can connect afterwards, the backup is from a Fipni that was set up differently: do step 2 again.

**The settings that only a person changes**, such as `approval_for` and `trusted_proxies`, are on the web page's
[Settings page](web.md#settings), where they count at once. To edit the file itself, for example when a mistake in it
keeps Fipni from starting:

```bash
docker compose stop
docker run --rm -it --user 65532:65532 -v fipni_data:/data docker.io/library/busybox vi /data/fipni/config.json
docker compose up -d
```

## Restarting and upgrading

Docker starts Fipni again with the computer. Podman does so only after
`systemctl --user enable podman-restart` and `loginctl enable-linger`.

**To upgrade**, keep a way back, then get the new version and start it. The data stays:

```bash
docker exec -it fipni fipni backup
docker tag ghcr.io/fipni-app/fipni fipni-before-upgrade
docker compose pull
docker compose down
docker compose up -d
```

If you build the image yourself, type `git pull` and `docker build -t ghcr.io/fipni-app/fipni .` in place of the third line.

Leave `down` in: without it, `podman-compose` goes on with the old version and does not say so. To see which one runs:
`docker exec fipni fipni version`. [backups.md](backups.md#going-back-to-an-older-fipni) says how to go back.

## What else is different in a container

- **The AI helper:** `127.0.0.1` is the container itself, so a model server on this computer has another name:
  `http://host.containers.internal:1234` with Podman, `http://host.docker.internal:1234` with Docker. Docker on Linux knows
  that name only with the line `extra_hosts: ["host.docker.internal:host-gateway"]` under `fipni:` in `docker-compose.yml`.
  The server must listen on more than `127.0.0.1`. Fipni then says that page text leaves this computer, because it cannot
  know better. **Only `http://` addresses work here:** the image has no list of the authorities that sign certificates, so
  Fipni trusts no `https://` server. Without encryption, keep the model server on this computer or on a network you trust.
- **The login lockout** may count everyone as one: to Fipni, all connections can come from the same address, and the list
  of signed-in devices shows that one.
- **"Fipni's certificate does not cover 172..."** in the log, after a new container: Docker gave it another address
  inside. No one uses that one, so there is nothing to do.

## When something is wrong

`docker logs fipni` shows what Fipni says.

| What you see | Likely cause |
|---|---|
| The connection breaks off at once ("connection reset", "broken pipe"), and the log says "Only this computer can connect" | Step 2 was skipped: do it, then `docker compose restart` |
| "Connection refused" | The container is not running, or the `ports` line has another address |
| "Client sent an HTTP request to an HTTPS server" | The address must begin with `https://` |
| A certificate error | No `fipni-cert.pem`, an old one, or a name that is not in it: `docker exec fipni fipni cert` lists what it covers |
| `cannot assign requested address` when starting | An address in `ports` is not one of this computer's right now |
| `permission denied` on `/data/fipni` | You put a folder of your own in place of the volume. It must belong to Fipni's user: `sudo chown 65532:65532 FOLDER`, or with Podman under your own account `podman unshare chown 65532:65532 FOLDER` |

## Tested

On 2026-12-22, on one Linux computer, with Docker 29.10.2 and Podman 5.8.9: everything that `scripts/docker-test.sh`
tries, and the commands on this page, one after the other (all but the `git` ones and Podman's two for starting with the
computer). It builds the image, uses it for real (REST, MCP, the
web page, backups), checks what must be refused, and checks that pages, keys and backups are there after a restart and in a
new container. The ARM image ran there on an imitated processor.

On 2026-12-24, with Docker 29.10.2: the ready-made image of v0.1.0-rc.2 as it comes from ghcr.io, on Intel/AMD, up to a Fipni that
answers, and an upgrade with `docker compose pull`.

**GitHub runs the same script** with Docker on Intel/AMD and on ARM at every push to `main` that changes more than the guides:
[the results are here](https://github.com/fipni-app/fipni/actions/workflows/docker.yml).

**Not tested:** Docker Desktop, a second real computer, and starting with the computer.
