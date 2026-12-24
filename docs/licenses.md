# License check

Done 2026-12-01 for the approved libraries, at the versions chosen then. This page is a record. M0, M1 and so on are the steps in
which Fipni was built, one after the other.

**How:** a temporary project outside this repository imported all five libraries (for the MCP
library, its `mcp` package). `go list -deps` listed the modules compiled in for linux/amd64,
linux/arm64, darwin/arm64 and windows/amd64, with `CGO_ENABLED=0`. License files were read
from the downloaded modules; the type was identified from their text or from the
`modernc.org/sqlite` third-party list. This is an engineering check, not legal advice.

**Result:** the compiled-in code is MIT, BSD, Apache-2.0 or public domain. Nothing found
prevents releasing Fipni under its license, provided releases ship the notices.

**Added 2026-12-23:** the releases also have a program for Macs with an Intel processor (darwin/amd64). It
has the same libraries as the one for Apple silicon. Every archive of a release has `LICENSE` and `NOTICES` in it.

**Added 2026-12-23, the icon:** `fipni-tray` is a program of its own, for Linux and Windows. It has two libraries that Fipni itself
does not have, the last two rows below, and beside them only `golang.org/x/sys`. Both were read at the versions in `go.mod`. A release has one `NOTICES` for both programs.

| Compiled in | License |
|---|---|
| `github.com/modelcontextprotocol/go-sdk` | Apache-2.0 and MIT (changing from MIT) |
| `go.yaml.in/yaml/v3` | MIT and Apache-2.0; has a NOTICE file |
| `modernc.org/sqlite` | BSD-3-Clause; includes SQLite (public domain); has third-party notices |
| `modernc.org/libc` | BSD-3-Clause; has third-party notices (including MIT) |
| `modernc.org/memory` | BSD-3-Clause; has extra license files |
| `modernc.org/mathutil` | BSD |
| `github.com/yuin/goldmark`, `google/jsonschema-go`, `segmentio/asm`, `segmentio/encoding`, `dustin/go-humanize` | MIT |
| `github.com/mattn/go-isatty`, `ncruces/go-strftime` (macOS and Windows only) | MIT |
| `filippo.io/age`, `filippo.io/hpke` | BSD |
| `github.com/google/uuid`, `remyoudompheng/bigfft`, `yosida95/uritemplate/v3` | BSD |
| `golang.org/x/crypto`, `oauth2`, `sync`, `sys`, `term`, `time` | BSD; license folder also has PATENTS where Go provides it |
| `fyne.io/systray` (only in `fipni-tray`) | Apache-2.0 |
| `github.com/godbus/dbus/v5` (only in `fipni-tray`, on Linux) | BSD-2-Clause |

**Not compiled in**
- `github.com/hashicorp/golang-lru/v2` is MPL-2.0 (and BSD). It is only in the wider list of
  modules.
- `c2sp.org/CCTV/age` has no license file in its download. It is not compiled in.

**Check again** when a library is added or upgraded, or if a package such as
`modernc.org/sqlite/vec` is newly imported (that one adds MIT code, `sqlite-vec`).
`test/notices_test.go` catches a missing library or version in `NOTICES`.

## Fipni's own license: AGPL-3.0-or-later (2026-12-20)

Fipni was MIT licensed until it went public; it is now under the GNU Affero General Public
License, version 3 or (at your option) any later version. `LICENSE` is the text from
gnu.org (`https://www.gnu.org/licenses/agpl-3.0.txt`), unchanged, under one copyright line.
It was compared with a second copy, shipped in a Linux distribution's package and checked
against that package's own record of its files: the two are the same except that the older
copy's three web links start `http://`.

**Fits with the libraries:** MIT, BSD, Apache-2.0 and public-domain code may be combined into
an AGPLv3 program, as long as their notices are kept, which `NOTICES` does. The compiled-in
list was taken again on 2026-12-20 (`go list -deps` for the same four targets, as above): it is
the table above, nothing more. MPL-2.0 (`hashicorp/golang-lru`, above) is still not compiled in,
and MPL-2.0 names the AGPLv3 as a license it may be combined with anyway. This is not legal
advice.

**Network use (AGPL section 13):** anyone who runs a changed copy of Fipni for other people
over a network must offer them its source. The web page's footer links to the source
repository, which makes this easy for the plain program.

## The container image (2026-12-22)
The image ([docker.md](docker.md)) starts from nothing (`FROM scratch`) and holds Fipni, `LICENSE` and
`NOTICES`, so it passes on no other program and no other license. `scripts/docker-test.sh` checks that nothing else
is in it. Fipni is built there with Go's own time zone data in it (`-tags timetzdata`): it is part of Go's
standard library, whose license `NOTICES` has, and the data itself is in the public domain.

## In the program since the web password (2026-12-21)
Two more packages of `golang.org/x/crypto` v0.55.0, already in the program since M6, are now
compiled in, to store the web password as an Argon2id hash: `argon2` and `blake2b`, which it
uses. `go.mod` now names `x/crypto` directly. `NOTICES` was rebuilt with `scripts/notices.sh`
and did not change: the module's license and `PATENTS` were already there. A look in both
packages' folders on 2026-12-21 found no license or notice file besides the module's own.

`golang.org/x/term` v0.45.0 (BSD-3-Clause, by the Go authors, with `PATENTS`) is compiled in
too, so `fipni web password` can read a password without showing it as it is typed, on Linux,
macOS and Windows alike. It needs only `golang.org/x/sys`, already in the program, and was
already among the libraries that age and x/crypto name. The other way, about 60 lines of our
own over `x/sys`, one file for Unix and one for Windows, was turned down (the maintainer's
choice, 2026-12-21). `NOTICES` was rebuilt with `scripts/notices.sh`; the change was only the
addition of x/term. Its one compiled-in package is the module's top folder, whose `LICENSE` and
`PATENTS` are in `NOTICES`.

## In the program since M8
`github.com/yuin/goldmark` v1.8.7 is now compiled in, to find links between pages. It is MIT
(as found in M0) and needs no other library. Its license file was read again on 2026-12-01;
`NOTICES` was rebuilt with `scripts/notices.sh`, and the change was only the addition of
goldmark. A search of its compiled-in packages (`util`, `text`, `ast`, `parser`, `renderer`,
`extension`) found no license or notice file, and no copyright line in a source file, below the
top. **Correction:** the M6 section below said every approved library was then in the
program; goldmark was not, until M8.

## In the program since M6
`filippo.io/age` v1.3.2 is now compiled in, for secrets, and with it `filippo.io/hpke` v0.4.0
and `golang.org/x/crypto` v0.55.0 (its packages `chacha20`, `chacha20poly1305`, `curve25519`,
`hkdf`, `pbkdf2`, `scrypt` and two internal ones). All three are BSD, as found in M0; on
2026-12-01 their license files were read again, and `x/crypto` also ships `PATENTS`, which
`NOTICES` includes. `NOTICES` was rebuilt with `scripts/notices.sh`; the change was only
additions for these three. A search of the compiled-in packages of these modules found no
license or notice files besides the ones at the top. Every approved library is now in the
program.

## In the program since M2
The MCP library and what it needs are now compiled in, so every approved library except
`filippo.io/age` (M6) is in the program. `NOTICES` was rebuilt, and the search for license
files below the top of each library was repeated on 2026-12-01 with the same result.

## In the program since M1
`modernc.org/sqlite`, `go.yaml.in/yaml/v3` and what they need. `NOTICES` is built by
`scripts/notices.sh` from the license, notice and patent files at the top of each library.
On 2026-12-01 a search of the compiled-in packages and their parent folders found no further
license or notice files below the top. Notices written inside source files were not checked.
