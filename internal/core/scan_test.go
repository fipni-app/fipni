package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// Fake secrets are put together while the test runs, so no file in the
// repository holds anything shaped like a real key or token. Code-hosting
// services scan pushed files for those and would block the push.
func fake(parts ...string) string { return strings.Join(parts, "") }

func secretSamples() map[string]string {
	return map[string]string{
		"rsa key":       fake("-----BEGIN ", "RSA PRIVATE KEY-----\nMIIEow\n-----END ", "RSA PRIVATE KEY-----"),
		"openssh key":   fake("-----BEGIN ", "OPENSSH PRIVATE KEY-----"),
		"pgp key":       fake("-----BEGIN ", "PGP PRIVATE KEY BLOCK-----"),
		"plain key":     fake("-----BEGIN ", "PRIVATE KEY-----"),
		"age key":       fake("AGE-SECRET", "-KEY-1", strings.Repeat("Q", 58)),
		"putty key":     fake("PuTTY-User", "-Key-File-3: ssh-ed25519"),
		"fipni key":     fake("fipni_", "key_", strings.Repeat("a", 64)),
		"fipni invite":  fake("fipni_", "invite_", strings.Repeat("b", 40)),
		"fipni login":   fake("fipni_", "login_", strings.Repeat("c", 40)),
		"fipni session": fake("fipni_", "session_", strings.Repeat("d", 64)),
		// The shape keys had before the program was renamed from Fifi.
		"old key":       fake("fifi_", "key_", strings.Repeat("e", 64)),
		"old invite":    fake("fifi_", "invite_", strings.Repeat("f", 40)),
		"github":        fake("gh", "p_", strings.Repeat("A1", 18)),
		"github pat":    fake("github", "_pat_", strings.Repeat("x", 30)),
		"aws":           fake("AK", "IA", "ABCDEFGHIJKLMNOP"),
		"slack":         fake("xo", "xb-", "1234567890-abcdef"),
		"openai":        fake("sk", "-proj-", strings.Repeat("z4", 15)),
		"stripe":        fake("sk", "_live_", strings.Repeat("9", 20)),
		"google":        fake("AI", "za", strings.Repeat("y", 35)),
		"jwt":           fake("ey", "J", strings.Repeat("a", 12), ".ey", "J", strings.Repeat("b", 12), ".", strings.Repeat("c", 12)),
		"bearer":        fake("Authorization: Bearer ", strings.Repeat("t", 30)),
		"address":       fake("postgres://app:", "hunter2x", "@db.local/app"),
		"PASSWORD=":     fake("PASSWORD=", "Tr0ub4dor&3"),
		"TOKEN=":        fake("TOKEN=", "abc123def456"),
		"json api key":  fake(`{"api_key": "`, "k3y-v4lu3-123", `"}`),
		"yaml password": fake("password: ", "correcthorse9battery"),
		"export":        fake("export GITHUB_TOKEN=", "abcdefgh12345"),
		"client secret": fake("client_secret = ", "s3cr3tv4lue"),
		"secret key":    fake("secret_key=", "Zx81234567"),
		"in backticks":  fake("password=`", "s3cr3tv4lue", "`"),
		"passphrase":    fake("Passphrase: ", "four-words+go-here"),

		// The short name starts a word: after a sign, or as a part of a joined name.
		"env name":       fake("DB_PASS=", "hunter2hunter2"),
		"digit before":   fake("db2pass: ", "hunter2hunter2"),
		"joined name":    fake("dbPass: ", "hunter2hunter2"),
		"capitals first": fake("DBPass: ", "hunter2hunter2"),
		"all capitals":   fake("myPASS=", "hunter2hunter2"),
		"accent before":  fake("cajónPass: ", "hunter2hunter2"),

		// Only the end of a value is dropped before it is judged.
		"in bold":           fake("**password: ", "hunter2hunter2**"),
		"ends a sentence":   fake("The password: ", "hunter2hunter2!"),
		"sign in the value": fake("password: ", "hunter!hunter"),
		"eight characters":  fake("password: ", "hunter22."),

		// A value that is let through does not hide the next one.
		"two names":        fake("Token: password: ", "hunter2hunter2"),
		"inside a word":    fake("compass: password: ", "hunter2hunter2"),
		"after a word":     fake("bypass=token=", "hunter2hunter2"),
		"after plain text": fake("token: generated-later, password: ", "hunter2hunter2"),
		"sk- second":       fake("sk-learn-pipelines-for-beginners and sk", "-proj-", strings.Repeat("z4", 15)),

		// Tokens of more services.
		"tailscale":       fake("ts", "key-auth-", strings.Repeat("k1", 8), "-", strings.Repeat("z4", 12)),
		"xai":             fake("x", "ai-", strings.Repeat("Ab3", 20)),
		"digitalocean":    fake("do", "p_v1_", strings.Repeat("0a", 32)),
		"gitlab":          fake("gl", "pat-", strings.Repeat("Ab", 10)),
		"gitlab, parts":   fake("gl", "pat-", strings.Repeat("Ab", 14), ".01.", "0w1234567"),
		"hugging face":    fake("h", "f_", strings.Repeat("Ab", 17)),
		"telegram":        fake("12345678", "90:A", strings.Repeat("Ab", 17)),
		"telegram in url": fake("https://api.example.org/bot12345678", "90:A", strings.Repeat("Ab", 17), "/getMe"),

		// Marks between the name and its value.
		"bold name":           fake("**Password:** ", "hunter2hunter2"),
		"bold, then a sign":   fake("**Password**: ", "hunter2hunter2"),
		"italic, then a sign": fake("_Password_: ", "hunter2hunter2"),
		"struck, then a sign": fake("~~Password~~: ", "hunter2hunter2"),
		"value in quotes":     fake("password: 'hunter2", "hunter2'"),
		"italic name":         fake("_Password:_ ", "hunter2hunter2"),
		"struck name":         fake("~~Password:~~ ", "hunter2hunter2"),
		"name as code":        fake("`password`: ", "hunter2hunter2"),
		"name, sign as code":  fake("`password:` ", "hunter2hunter2"),
		"name in quotes":      fake("'password': ", "hunter2hunter2"),
		"value as code":       fake("**Password:** `", "hunter2hunter2", "`"),
		"bold code":           fake("Password: **`", "hunter2hunter2", "`**"),
		"a mark apart":        fake("password: * ", "hunter2hunter2"),

		// A row of a table: the value may be in the next cell.
		"table":               fake("| root password | ", "hunter2hunter2 |"),
		"table, tight":        fake("|password|", "hunter2hunter2|"),
		"table, indented":     fake(" \t| password | ", "hunter2hunter2 |"),
		"table, bold name":    fake("| **Password** | ", "hunter2hunter2 |"),
		"table, name and :":   fake("| **Password:** | ", "hunter2hunter2 |"),
		"table, bold code":    fake("| Password | **`", "hunter2hunter2", "`** |"),
		"table, in one cell":  fake("| Router | password: ", "hunter2hunter2 |"),
		"table, second value": fake("| token | unknown | password | ", "hunter2hunter2 |"),
		"table, name twice":   fake("| token | password | ", "hunter2hunter2 |"),

		// A sign at the start does not make a placeholder: its shape must be whole.
		"starts with $":   fake("password: ", "$uperS3cretValue!"),
		"starts with *":   fake("password: ", "*Starred123456"),
		"starts with <":   fake("password: ", "<hunter2hunter2"),
		"starts with %":   fake("password: ", "%hunter2hunter2"),
		"starts with {":   fake("password: ", "{hunter2hunter2"),
		"starts with [":   fake("password: ", "[hunter2hunter2"),
		"starts with (":   fake("password: ", "(hunter2hunter2"),
		"starts with .":   fake("password: ", ".hunter2hunter2"),
		"starts with ~":   fake("password: ", "~hunter2hunter2"),
		"in brackets":     fake("password: ", "[hunter2hunter2]"),
		"in parentheses":  fake("password: ", "(hunter2hunter2)"),
		"$ and a digit":   fake("password: ", "$ecret2go"),
		"after a shape":   fake("password: ", "${NAME}hunter2hunter2"),
		"address, $":      fake("postgres://app:", "$uper2x", "@db.local/app"),
		"address, letter": fake("postgres://app:", "hunterx", "@db.local/app"),

		// The longer names count inside a word too.
		"joined capitals": fake("MYSQLPASSWORD=", "hunter2hunter2"),
		"joined small":    fake("authtoken: ", "hunter2hunter2"),
		"joined, accent":  fake("cajónpassword: ", "hunter2hunter2"),

		// Punctuation at the end counts for the length; Markdown marks do not.
		"eight with !":       fake("password: ", "hunter2!"),
		"eight with !, bold": fake("**password: ", "hunter2!**"),

		// A date with anything more to it is judged like any other value, and so
		// are digits that are no date.
		"date and more":    fake("password: ", "2026-12-14hunter"),
		"more and a date":  fake("password: ", "hunter2026-12-14"),
		"two dates":        fake("password: ", "2026-12-142026-12-14"),
		"no such month":    fake("password: ", "2026-13-14"),
		"month nought":     fake("password: ", "2026-00-14"),
		"no such day":      fake("password: ", "2026-12-32"),
		"day nought":       fake("password: ", "2026-12-00"),
		"digits, no marks": fake("password: ", "20261214"),
		"digits, one mark": fake("password: ", "202612-14"),
		"address, a date":  fake("postgres://app:", "2026-12-14", "@db.local/app"),

		// Only a dated round of work and a list of packages after it pass, as in
		// "The 2026-12-17 pass: libtiff6, ntfy 2.38.2": each of these lacks a part
		// of that, or holds a secret further on.
		"pass, a package":        fake("pass: ", "libtiff6, ntfy 2.38.2"),
		"pass, only a date":      fake("2026-12-17 pass: ", "hunter2hunter2, changed"),
		"pass, only the":         fake("The pass: ", "hunter2hunter2, changed"),
		"pass, no such date":     fake("The 2026-13-17 pass: ", "hunter2hunter2, changed"),
		"pass, inside a word":    fake("Lathe 2026-12-17 pass: ", "hunter2hunter2, changed"),
		"pass, no list":          fake("The 2026-12-17 pass: ", "hunter2hunter2"),
		"pass, two words":        fake("The 2026-12-17 pass: ", "hunter2hunter2 changed, again"),
		"pass, a capital":        fake("The 2026-12-17 pass: ", "Hunter2hunter2, changed"),
		"pass, a sign":           fake("The 2026-12-17 pass: ", "hunter2!hunter, changed"),
		"pass, = for :":          fake("The 2026-12-17 pass=", "hunter2hunter2, changed"),
		"password, dated":        fake("The 2026-12-17 password: ", "hunter2hunter2, changed"),
		"pass, then a secret":    fake("The 2026-12-17 pass: libtiff6, ntfy 2.38.2, token: ", "hunter2hunter2"),
		"pass, a secret as name": fake("The 2026-12-17 pass: sk", "-proj-", strings.Repeat("z4", 15), ", changed"),

		// Only a command passes, after settings that are each a screen's number or
		// a file path.
		"command, a secret later":   fake("**Without the password:** `DISPLAY=:0 SUDO_ASKPASS=/usr/bin/ask sudo -A x --token=", "hunter2hunter2`"),
		"command, a secret after":   fake("**Without the password:** `DISPLAY=:0 sudo -A x`, then PASS=", "hunter2hunter2"),
		"command, a secret first":   fake("password: `MYSQL_PWD=", "hunter2hunter2 mysql -u root`"),
		"command, a secret second":  fake("password: `DISPLAY=:0 MYSQL_PWD=", "hunter2hunter2 mysql -u root`"),
		"command, a known name":     fake("password: `DISPLAY=:0 DB_PASS=", "hunter2hunter2 x`"),
		"setting, no command":       fake("password: `", "DISPLAY=:0`"),
		"setting, not code":         fake("password: ", "DISPLAY=:0 sudo -A x"),
		"value that ends in =":      fake("password: `", "QUJDREVGR0g=`"),
		"a path, then a secret":     fake("password: `KEY=/run/x:", "hunter2hunter2 x`"),
		"a number, then a secret":   fake("password: `DISPLAY=:0", "hunter2hunter2 x`"),
		"setting with small letter": fake("password: `", "hunter=:0 x`"),

		// A token in a row of a table, in bold and as code, with a note after it.
		"table, push token": fake("| Push token | **`", "aB3dE5", "gH7j", "`** — for the phone; kept by the agent |"),

		"spanish":              fake("contraseña: ", "hunter2hunter2"),
		"spanish, capitals":    fake("CONTRASEÑA=", "hunter2hunter2"),
		"spanish, no mark":     fake("contrasena: ", "hunter2hunter2"),
		"spanish, mark apart":  fake("contrasen\u0303a: ", "hunter2hunter2"),
		"spanish, in a table":  fake("| Contraseña | ", "hunter2hunter2 |"),
		"spanish, inside name": fake("micontraseña: ", "hunter2hunter2"),
	}
}

func TestScannerFindsSecrets(t *testing.T) {
	for name, text := range secretSamples() {
		found := FindSecrets("content", "Some notes.\n"+text+"\nMore notes.")
		if len(found) == 0 {
			t.Errorf("%s: not found", name)
			continue
		}
		if found[0].Line != 2 || found[0].Field != "content" {
			t.Errorf("%s: %+v", name, found)
		}
	}
}

// Ordinary writing about secrets, and placeholders, must still be saved.
func TestScannerLeavesOrdinaryTextAlone(t *testing.T) {
	for _, text := range []string{
		"We keep the password in Fipni's secrets, never in a page.",
		"TOKEN=<in Fipni secrets>",
		"PASSWORD=${DB_PASSWORD}",
		"password: ********",
		"api_key: changeme",
		"secret_key = your_key_here",
		"token: [redacted]",
		"tokenizer: unicode61 remove_diacritics",
		"pwd: projects/fipni-2",
		"password_reset_url: /account/reset",
		"Run curl http://127.0.0.1:8765/api/v1/pages",
		"See https://example.org:8443/path?x=1",
		"The token: is refreshed daily.",
		"secret: see the vault",
		"credentials: stored apart",
		"Authorization: Bearer ${FIPNI_KEY}",
		"sk-learn is a library",
		"The fipni_key_ prefix marks an agent key.",
		"Keys made before the rename start fifi_key_ instead.",
		"password: fipni-secret-2",
		// The placeholder word from before the rename still counts.
		"password: fifi-secret-2",
		"| password | where it is kept |",
		"-----BEGIN CERTIFICATE-----",
		"-----BEGIN PUBLIC KEY-----",

		// The name is the end of another word.
		"compass: 51.5072N,0.1276W",
		"bypass: 10.0.0.0/8",
		"brújulapass: 51.5072N",
		"cafépass: 51.5072N",
		"BYPASS=10.0.0.0/8",

		// A value of letters only, also with - _ . between them, is a word.
		"compass: northwestern",
		"The wifi password: generated by the router at first start",
		"Token: unknown-yet",
		"bypass: capacitor-across-the-relay",
		"password: correcthorsebattery",
		"Passphrase: four-words_go.here",
		"token: contraseña-señalada",
		"token: contrasen\u0303a-sen\u0303alada", // the same, each accent a character of its own

		// Marks and punctuation at the end of a value are not part of it.
		"Token: **unknown**",
		"| Manifest state | Discovery pass: | token: unknown? |",
		"**the same token: printed**",
		"_the same token: somewhere_",
		"~~the same token: somewhere~~",
		"|token: somewhere|",
		"Is it the same token: somewhere?",
		"Not the same token: somewhere!",
		"The token: somewhere: in the vault",
		"(the token: somewhere)",
		"[the token: somewhere]",
		"{the token: somewhere}",
		"<the token: somewhere>",
		"The token: somewhere…",
		"The token: somewhere).**",
		"| Laptop | `frpc` daemon, config, same token | **unknown** |",
		"| Manifest state | Discovery pass | unknown? |",
		"pass: ********** ",
		"pass: ????????",
		"pass: 1234567**", // seven characters, and two marks
		"_pass: 1234567_",
		"pass: **1234567",
		"the same token: somewhere|",
		"token: señal7é**", // seven characters, in more bytes
		"TOKEN=<password=in/the/vault>",

		"sk-learn-pipelines-for-beginners-part-two",
		"tskey-auth-rotation-for-the-laptop",

		// Only the short name must start a word, and the Spanish word "clave"
		// has too many ordinary meanings.
		"| bypass | 10.0.0.0/8 |",
		"clave: hunter2hunter2",
		"passwordless: 10.0.0.0/8",

		// Marks and cells around ordinary words.
		"**Password:** generated at the first start",
		"**Password:** ********",
		"| Password | <in Fipni secrets> |",
		"| Password | **unknown** |",
		"| Password | | changed on 2026-12-14 |",
		"| Password |changed|2026-12-14 |",
		"| Token | unknown | 10.0.0.0/8 |",
		"|---|---|",

		// A bar stands between name and value only in a row of a table, that
		// is, in a line that starts with one.
		"grep -E 'pass|token|10.0.0.0/8' notes.txt",
		"password | 10.0.0.0/8",

		// Whole placeholders, also with marks and punctuation around them.
		"password: <made_at_start_2>",
		"password: <made_at_start_2>/more-2",
		"password: <made_at_start_2 and then changed>",
		"password: **<made_at_start_2>**",
		"password: ${DB_PASSWORD_2}.",
		"password: {{vault_password_2}}",
		"password: ${{secrets.PASSWORD_2}}",
		"password: {password_2}",
		"password: %DB_PASSWORD_2%",
		"password: $DB_PASSWORD_2",
		"password: $DB_PASSWORD_2)",
		"password=$db_password",
		"password=$env:DB_PASSWORD_2",
		"credentials=${DB_USER_2}:${DB_PASSWORD_2}",
		"password=$(openssl rand -hex 32)",
		"password: 00000000",
		"password: ••••••••",
		"password: **00000000**",
		"password: (generated at the first start)",
		"password: [generated at the first start]",
		"password: {generated",
		"postgres://app:[password]@db.local/app",
		"postgres://app:{password}@db.local/app",
		"postgres://app:***@db.local/app",

		// File paths and links.
		"password: /run/secrets/db2",
		"credentials: ~/.config/app2/key",
		"credentials: ./app2/key",
		"credentials: ../app2/key",
		"credentials: $HOME/.config/app2/key",
		"credentials: ${HOME}/.config/app2/key",
		"credentials: [step-2-notes](/setup/step-2)",
		"credentials: [the step-2 notes](/setup/step-2)",
		"credentials: [step-2-notes][2]",
		"credentials: [[setup/step-2]]",
		"credentials: ![step-2-picture](/setup/step-2)",

		// A value that is only a date, also with marks and punctuation around it.
		"Token: 2026-12-14",
		"| Token | 2026-12-14 |",
		"| Pass | **2026-01-31** |",
		"password changed, new token: (2026-10-09).",

		// A round of work with its date, and the packages it was about.
		"## ✅ The 2026-12-17 pass: libtalloc2, libwbclient0, bluez/libbluetooth3 and a reboot (per the agent)",
		"## ✅ The 2026-11-26 pass: libtiff6, ntfy 2.38.2, and Docker 29.10.1 (per the agent)",
		"## ✅ The 2026-11-26 pass: python3-jwt 0.6, libtiff6 2.6, Fluxer 2026.1124.80040, and Docker 29.10.1 (per the agent)",
		"The 2026-11-26 pass: libstdc++6, ntfy",
		"After the 2026-11-26 pass: libtiff6, ntfy",

		// A command after a sentence that ends in "password:".
		"🔑 **How a session installs a package here without the password:** `DISPLAY=:0 SUDO_ASKPASS=/usr/bin/ksshaskpass sudo -A <command>` pops a password dialog on the screen",
		"without the password: `DISPLAY=:10.0 sudo -A x`",
		"without the password: `SSH_AUTH_SOCK=/run/user/1000/agent.2 DISPLAY=:0 ssh db2`",
	} {
		if found := FindSecrets("content", text); len(found) != 0 {
			t.Errorf("%q: %+v", text, found)
		}
	}
}

// What the agent is told says where, never what.
func checkRefusal(t *testing.T, err error, value string) {
	t.Helper()
	var found *SecretFound
	if !errors.As(err, &found) || ErrorCode(err) != "secret_like" {
		t.Fatalf("error = %v, want secret_like", err)
	}
	if strings.Contains(err.Error(), value) {
		t.Errorf("the refusal shows the value: %v", err)
	}
	if !strings.Contains(err.Error(), "line") {
		t.Errorf("the refusal does not say where: %v", err)
	}
}

func TestSecretLikeWritesAreRefused(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	value := fake("hunter", "2-is-not-a-good-one")
	secret := "notes\nPASSWORD=" + value

	_, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: secret})
	checkRefusal(t, err, value)
	if _, err := s.read("p"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the page was saved: %v", err)
	}
	_, err = s.Create("alice", NewPage{Path: "p", Title: "TOKEN=" + value, Content: "x"})
	checkRefusal(t, err, value)

	// An ordinary page is saved as always.
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "the password lives in Fipni's secrets"}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Update("alice", "p", 1, store.Change{Content: &secret})
	checkRefusal(t, err, value)
	s.unchanged(t, "p", 1, "the password lives in Fipni's secrets")

	// Another agent's change is refused before any approval is asked: a
	// person is never asked to approve something that could not be saved.
	_, err = s.Update("bob", "p", 1, store.Change{Content: &secret})
	checkRefusal(t, err, value)
	if open, _ := s.store.Approvals(false, 10); len(open) != 0 {
		t.Errorf("a request was made: %+v", open)
	}

	// The log records the refusal, without the value.
	entries, _ := s.store.Activity("", 20)
	refused := 0
	for _, e := range entries {
		if strings.Contains(e.Path+e.Detail+e.Action, value) {
			t.Errorf("the log holds the value: %+v", e)
		}
		if strings.HasPrefix(e.Action, "refused") && strings.HasPrefix(e.Detail, "secret_like: ") {
			refused++
		}
	}
	if refused != 4 {
		t.Errorf("%d refusals logged, want 4", refused)
	}
}

// Text that got in before the scanner existed cannot come back through a
// restore, nor through an approval stored back then.
func TestOlderSecretsCannotComeBack(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	value := fake("AK", "IA", "QRSTUVWXYZ123456")

	// Written straight to the store, as an older version of Fipni would have.
	old, err := s.store.Create("old", "T", "key "+value, nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.Delete("old", 1, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Restore("alice", old.ID, "")
	checkRefusal(t, err, value)
	if _, err := s.store.Trashed(old.ID); err != nil {
		t.Errorf("the page left the trash: %v", err)
	}

	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "alice's"}); err != nil {
		t.Fatal(err)
	}
	page, _ := s.read("p")
	request, err := s.store.RequestApproval(store.Approval{Agent: "bob", Action: "update", PageID: page.ID, Path: "p",
		Revision: 1, Change: `{"content":"key ` + value + `"}`, Reason: ReasonNotOwner}, time.Hour, MaxWaiting)
	if err != nil {
		t.Fatal(err)
	}
	s.decide(t, request.ID, true)
	_, err = s.ApplyApproval("bob", request.ID)
	checkRefusal(t, err, value)
	s.unchanged(t, "p", 1, "alice's")
}

// A page's path is in every list, link and log line, so it is checked too, when
// it is chosen: for a new page, for a move, and for a page brought back to a new
// path. A page that has such a path from before can still be changed, trashed,
// brought back to where it was, and moved to a better one.
func TestAChosenPathIsChecked(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	token := fake("gh", "p_", strings.Repeat("a1b2c3", 6))
	bad := "notes/" + token + "/setup"
	refused := func(err error) {
		t.Helper()
		checkRefusal(t, err, token)
		if err != nil && !strings.Contains(err.Error(), "in the path") {
			t.Errorf("the refusal does not say it is the path: %v", err)
		}
		if _, err := s.store.Get(bad); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("a page is at the path now: %v", err)
		}
	}

	_, err := s.Create("alice", NewPage{Path: bad, Title: "T", Content: "x"})
	refused(err)

	made, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "x"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Move("alice", "p", 1, bad)
	refused(err)
	// Refused before any approval is asked, as for a page's text.
	_, err = s.Move("bob", "p", 1, bad)
	refused(err)

	if _, err := s.Delete("alice", "p", 1); err != nil {
		t.Fatal(err)
	}
	_, err = s.Restore("alice", made.ID, bad)
	refused(err)
	_, err = s.Restore("bob", made.ID, bad)
	refused(err)
	if open, _ := s.store.Approvals(false, 10); len(open) != 0 {
		t.Errorf("a request was made: %+v", open)
	}
	if _, err := s.Restore("alice", made.ID, "q"); err != nil {
		t.Errorf("an ordinary new path: %v", err)
	}

	// The log records the five refusals, and none of them holds the path.
	entries, _ := s.store.Activity("", 50)
	logged := 0
	for _, e := range entries {
		if strings.Contains(e.Path+e.Detail+e.Action, token) {
			t.Errorf("the log holds the path: %+v", e)
		}
		if strings.HasPrefix(e.Action, "refused") && strings.HasPrefix(e.Detail, "secret_like: ") {
			logged++
		}
	}
	if logged != 5 {
		t.Errorf("%d refusals logged, want 5", logged)
	}
}

func TestAPathFromBeforeTheCheckStaysUsable(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	old := "notes/" + fake("gh", "p_", strings.Repeat("a1b2c3", 6))
	// Written straight to the store, as an older version of Fipni would have.
	page, err := s.store.Create(old, "T", "x", nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	text := "y"
	if _, err := s.Update("alice", old, 1, store.Change{Content: &text}); err != nil {
		t.Fatalf("a change of its text: %v", err)
	}
	for _, back := range []string{"", old} {
		if _, err := s.Delete("alice", old, 2); err != nil {
			t.Fatalf("to the trash: %v", err)
		}
		if _, err := s.Restore("alice", page.ID, back); err != nil {
			t.Fatalf("back to where it was (%d characters sent): %v", len(back), err)
		}
	}
	if _, err := s.Move("alice", old, 2, "notes/setup"); err != nil {
		t.Fatalf("to a better path: %v", err)
	}
	// Back to the old one is a choice again.
	_, err = s.Move("alice", "notes/setup", 2, old)
	checkRefusal(t, err, old)

	// From the trash it may go to a better path too.
	other, err := s.store.Create(old+"-3", "T", "x", nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("alice", old+"-3", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore("alice", other.ID, "notes/other"); err != nil {
		t.Fatalf("from the trash to a better path: %v", err)
	}

	// A request stored before the check is refused when it is carried out.
	request, err := s.store.RequestApproval(store.Approval{Agent: "bob", Action: "create", Path: old + "-2",
		Change: `{"title":"T","content":"x"}`, Reason: ReasonAllChanges}, time.Hour, MaxWaiting)
	if err != nil {
		t.Fatal(err)
	}
	s.decide(t, request.ID, true)
	_, err = s.ApplyApproval("bob", request.ID)
	checkRefusal(t, err, old)
}
