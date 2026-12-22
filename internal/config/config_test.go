package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestOnlyThisComputer(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:8765", "127.0.0.2:0", "[::1]:8765"} {
		if err := CheckLocal(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	// 192.0.2.x is reserved for examples. A name such as "localhost" is refused
	// too: what a name points to can be changed.
	for _, no := range []string{":8765", "0.0.0.0:8765", "[::]:8765", "192.0.2.5:8765", "localhost:8765", "example.com:80", "127.0.0.1", "127.0.0.1:x"} {
		if CheckLocal(no) == nil {
			t.Errorf("%q should be refused", no)
		}
	}
}

func TestLoad(t *testing.T) {
	load := func(text string) (Config, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return Load(dir)
	}
	if c, err := Load(t.TempDir()); err != nil || !reflect.DeepEqual(c, Default()) || c.DepthWarning != 10 {
		t.Errorf("no file: %+v, %v", c, err)
	}
	if c, err := load(`{"depth_warning":4}`); err != nil || c.DepthWarning != 4 || c.Listen != Default().Listen {
		t.Errorf("part set: %+v, %v", c, err)
	}
	if every, err := Default().Interval(); err != nil || every != 24*time.Hour || Default().BackupKeep != 14 {
		t.Errorf("default backups: %v, %d, %v", every, Default().BackupKeep, err)
	}
	// A source counts as old after source_max_age_days, 1 or more (M9).
	if c, err := load(`{"source_max_age_days":30}`); err != nil || c.SourceMaxAgeDays != 30 || Default().SourceMaxAgeDays != 180 {
		t.Errorf("source_max_age_days: %+v, %v", c, err)
	}
	// An unfinished to-do counts as stale after todo_stale_days, 1 to 36500 (M12).
	if c, err := load(`{"todo_stale_days":36500}`); err != nil || c.TodoStaleDays != 36500 {
		t.Errorf("the most todo_stale_days: %+v, %v", c, err)
	}
	if c, err := load(`{"todo_stale_days":7}`); err != nil || c.TodoStaleDays != 7 || Default().TodoStaleDays != 30 {
		t.Errorf("todo_stale_days: %+v, %v", c, err)
	}
	if _, err := load(`{"todo_stale_days":0}`); err == nil || !strings.Contains(err.Error(), "todo_stale_days must be from 1 to 36500") {
		t.Errorf("todo_stale_days 0: the refusal does not name the setting: %v", err)
	}
	if c, err := load(`{"backup_every":"off"}`); err != nil {
		t.Error(err)
	} else if every, _ := c.Interval(); every != 0 {
		t.Errorf("off: %v", every)
	}
	if got, err := Default().BackupFolder("/srv/fipni/data/"); err != nil || got != "/srv/fipni/data-backups" && runtime.GOOS != "windows" {
		t.Errorf("default backup folder: %q, %v", got, err)
	}
	for _, bad := range []string{`{"backup_keep":0}`, `{"backup_every":"daily"}`, `{"backup_every":"1s"}`, `{"backup_every":""}`,
		`{"backup_every":"-24h"}`, `{"backup_dir":"relative/place"}`, `{"source_max_age_days":0}`, `{"todo_stale_days":0}`, `{"todo_stale_days":-5}`, `{"todo_stale_days":36501}`, `{"todo_stale_days":200000}`} {
		if _, err := load(bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
	for _, bad := range []string{`{"depth_warnin":4}`, `{"depth_warning":0}`, `{"listen":"0.0.0.0:1"}`, `{} {}`, `nope`} {
		if _, err := load(bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
}

func TestSafetySettings(t *testing.T) {
	load := func(text string) (Config, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return Load(dir)
	}

	// The defaults are the maintainer's choices, and leaving a setting out keeps its
	// default (agents_may_stop must not become false by being absent).
	c, err := load(`{"depth_warning":4}`)
	if err != nil || c.ApprovalFor != ApprovalOthersPages || !c.AgentsMayStop {
		t.Errorf("defaults: %+v, %v", c, err)
	}
	if window, changes, err := c.Brake(); err != nil || window != 10*time.Minute || changes != 60 {
		t.Errorf("default brake: %v, %d, %v", window, changes, err)
	}

	c, err = load(`{"approval_for":"all_changes","agents_may_stop":false,"brake_window":"1h","brake_changes":5}`)
	if err != nil || c.ApprovalFor != ApprovalAllChanges || c.AgentsMayStop {
		t.Errorf("all set: %+v, %v", c, err)
	}
	if window, changes, _ := c.Brake(); window != time.Hour || changes != 5 {
		t.Errorf("brake: %v, %d", window, changes)
	}
	if c, err := load(`{"approval_for":"nothing","brake_window":"off"}`); err != nil {
		t.Error(err)
	} else if window, _, _ := c.Brake(); window != 0 || c.ApprovalFor != ApprovalNothing {
		t.Errorf("off: %v, %q", window, c.ApprovalFor)
	}

	// A mistake in a safety setting stops Fipni from starting; it never falls
	// back to something else.
	for _, bad := range []string{
		`{"approval_for":""}`, `{"approval_for":"others"}`, `{"approval_for":"Nothing"}`,
		`{"agents_may_stop":"no"}`, `{"agents_may_stop":0}`,
		`{"brake_window":""}`, `{"brake_window":"fast"}`, `{"brake_window":"30s"}`, `{"brake_window":"25h"}`,
		`{"brake_window":"-10m"}`, `{"brake_window":"OFF"}`,
		`{"brake_changes":0}`, `{"brake_changes":-1}`, `{"brake_changes":0,"brake_window":"off"}`, `{"brake_changes":1.5}`,
		`{"brake":"off"}`,
	} {
		if _, err := load(bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
}

// 192.0.2.x and 203.0.113.x are reserved for examples; the others are private
// ranges.
func TestNetworkAddresses(t *testing.T) {
	for _, ok := range []string{"192.168.1.5:8766", "10.0.0.2:1", "172.16.3.4:8766", "100.64.0.1:8766", "100.127.255.254:8766", "[fd00::1]:8766", "127.0.0.1:0", "0.0.0.0:8766"} {
		if err := CheckNetwork(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, no := range []string{":8766", "[::]:8766", "203.0.113.9:8766", "8.8.8.8:8766", "100.128.0.1:8766",
		"100.63.255.255:8766", "172.32.0.1:8766", "[2001:db8::1]:8766", "myhost:8766", "192.168.1.5", "192.168.1.5:70000",
		// Any IP has one spelling, with a port; and what is near it is not it.
		"0.0.0.0", "0.0.0.0:70000", "0:8766", "[::ffff:0.0.0.0]:8766", "0.0.0.1:8766", "255.255.255.255:8766", "224.0.0.1:8766",
		"169.254.3.4:8766", "[fe80::1]:8766"} {
		if CheckNetwork(no) == nil {
			t.Errorf("%q should be refused", no)
		}
	}
	load := func(text string) error {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(dir)
		return err
	}
	if Default().NetworkListen != "" {
		t.Error("the network must be off by default")
	}
	if err := load(`{"network_listen":"192.168.1.5:8766","network_names":["nas.home.example","nas"]}`); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{`{"network_names":["nas"]}`, `{"network_listen":"[::]:8766"}`, `{"listen":"0.0.0.0:8765"}`, `{"listen":"192.168.1.5:8765"}`,
		`{"network_listen":"192.168.1.5:8766","network_names":["*.example"]}`,
		`{"network_listen":"192.168.1.5:8766","network_names":["UPPER"]}`, `{"network_listen":"192.168.1.5:8766","network_names":[""]}`} {
		if load(bad) == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
}

// The AI helper (M11) is off unless the person sets ai_url; a mistake in its
// settings stops Fipni from starting, and the error never repeats the address,
// which could hold a password.
func TestAISettings(t *testing.T) {
	load := func(text string) (Config, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return Load(dir)
	}
	if c := Default(); c.AIOn() || c.AIURL != "" || c.AIModel != "" {
		t.Errorf("the helper is on by default: %+v", c)
	}
	if c, err := load(`{"depth_warning":4}`); err != nil || c.AIOn() {
		t.Errorf("absent: %+v, %v", c, err)
	}
	for text, address := range map[string]string{
		`{"ai_url":"http://127.0.0.1:1234","ai_model":"text-embedding-nomic-embed-text-v1.5"}`: "http://127.0.0.1:1234",
		`{"ai_url":"http://127.0.0.1:1234/","ai_model":"m"}`:                                   "http://127.0.0.1:1234",
		`{"ai_url":"https://localhost:8443","ai_model":"m"}`:                                   "https://localhost:8443",
		`{"ai_url":"http://[::1]:1234","ai_model":"m"}`:                                        "http://[::1]:1234",
	} {
		c, err := load(text)
		if err != nil || !c.AIOn() || c.AIAddress() != address {
			t.Errorf("%s: on %v, address %q, %v", text, c.AIOn(), c.AIAddress(), err)
		}
	}
	// Emptying ai_url alone turns it off; the model's name may stay.
	if c, err := load(`{"ai_url":"","ai_model":"m"}`); err != nil || c.AIOn() {
		t.Errorf("off with a model: %+v, %v", c, err)
	}

	for _, bad := range []string{
		`{"ai_url":"127.0.0.1:1234","ai_model":"m"}`,
		`{"ai_url":"ftp://127.0.0.1:1234","ai_model":"m"}`,
		`{"ai_url":"http://","ai_model":"m"}`,
		`{"ai_url":"http:127.0.0.1","ai_model":"m"}`,
		`{"ai_url":"http://127.0.0.1:1234/v1","ai_model":"m"}`,
		`{"ai_url":"http://127.0.0.1:1234/v1/embeddings","ai_model":"m"}`,
		`{"ai_url":"http://127.0.0.1:1234?key=x","ai_model":"m"}`,
		`{"ai_url":"http://127.0.0.1:1234?","ai_model":"m"}`,
		`{"ai_url":"http://127.0.0.1:1234#x","ai_model":"m"}`,
		`{"ai_url":"http://127.0.0.1:1234"}`,
		`{"ai_url":"http://127.0.0.1:1234","ai_model":"  "}`,
		`{"ai_url":"http://127.0.0.1:1234","ai_model":"m\nAI helper: off"}`,
		`{"ai_url":" http://127.0.0.1:1234","ai_model":"m"}`,
		`{"ai_url":true}`,
		`{"ai":"http://127.0.0.1:1234"}`,
	} {
		if _, err := load(bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
	_, err := load(`{"ai_url":"http://someone:fake-password-1@127.0.0.1:1234","ai_model":"m"}`)
	if err == nil || strings.Contains(err.Error(), "fake-password-1") || strings.Contains(err.Error(), "someone") {
		t.Errorf("a name and password in ai_url: %v", err)
	}
}

// AIHere tells an address on this computer from any other, so the warnings
// can say when page text leaves it. A home-network address counts as
// elsewhere: the text leaves this computer to reach it.
func TestAIHere(t *testing.T) {
	for address, here := range map[string]bool{
		"http://127.0.0.1:1234":     true,
		"http://127.0.0.2:1234/":    true,
		"http://localhost:1234":     true,
		"https://LocalHost:8443":    true,
		"http://[::1]:1234":         true,
		"http://192.168.1.20:1234":  false,
		"http://10.0.0.5:1234":      false,
		"https://api.example.com":   false,
		"http://localhost.example":  false,
		"http://127.0.0.1.example":  false,
		"http://[::ffff:8.8.8.8]:1": false,
	} {
		if got := (Config{AIURL: address}).AIHere(); got != here {
			t.Errorf("%s: here %v, want %v", address, got, here)
		}
	}
}

// trusted_proxies: none by default; addresses and ranges, IPv4 and IPv6, are
// read as ranges; anything else is refused with the entry named.
func TestTrustedProxies(t *testing.T) {
	if got := Default().Proxies(); len(got) != 0 {
		t.Fatalf("trusted by default: %v", got)
	}
	c, err := Parse([]byte(`{"trusted_proxies":["127.0.0.1","10.0.0.0/8","::1","fd00::/8","::ffff:192.0.2.1","::ffff:192.0.2.0/120"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range c.Proxies() {
		got = append(got, p.String())
	}
	want := []string{"127.0.0.1/32", "10.0.0.0/8", "::1/128", "fd00::/8", "192.0.2.1/32", "192.0.2.0/24"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("read as %q, want %q", got, want)
	}
	for _, bad := range []string{"localhost", "10.0.0.0/33", "10.0.0.1:80", "", "fe80::1%eth0", "10.0.0"} {
		_, err := Parse([]byte(`{"trusted_proxies":["` + bad + `"]}`))
		if err == nil || !strings.Contains(err.Error(), "trusted_proxies") || !strings.Contains(err.Error(), "not your whole network") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// Every address there is, however it is written, is nobody's proxy.
	for _, everyone := range []string{"0.0.0.0/0", "::/0", "10.0.0.1/0", "fd00::1/0", "::ffff:0.0.0.0/96", "::ffff:10.0.0.1/0"} {
		_, err := Parse([]byte(`{"trusted_proxies":["127.0.0.1","` + everyone + `"]}`))
		if err == nil || !strings.Contains(err.Error(), "every address there is") || !strings.Contains(err.Error(), everyone) {
			t.Errorf("%q: %v", everyone, err)
		}
	}
}

// Any IP is off unless it is asked for, takes names as one address does, and is
// for IPv4: who asks for every IPv6 address is told what to use instead.
func TestAnyIP(t *testing.T) {
	if AnyIP(Default().NetworkListen) {
		t.Error("any IP must be off by default")
	}
	c, err := Parse([]byte(`{"network_listen":"0.0.0.0:8766","network_names":["nas"]}`))
	if err != nil || !AnyIP(c.NetworkListen) {
		t.Errorf("any IP: %+v %v", c.NetworkListen, err)
	}
	for _, not := range []string{"", "0.0.0.0", "192.168.1.5:8766", "127.0.0.1:8766", "[::]:8766", ":8766"} {
		if AnyIP(not) {
			t.Errorf("%q is taken for any IP", not)
		}
	}
	for _, all := range []string{"[::]:8766", "[0:0::0]:8766"} {
		if err := CheckNetwork(all); err == nil || !strings.Contains(err.Error(), "IPv6") || !strings.Contains(err.Error(), "Use 0.0.0.0 ") {
			t.Errorf("%s: the refusal does not say what to use instead: %v", all, err)
		}
	}
}

// network_names also takes this computer's own private address, for a Fipni in a
// container, which cannot see it (the maintainer, 2026-12-22). A public address
// never goes in, and one with a mistake in it does not pass for a host name.
func TestAddressesInNetworkNames(t *testing.T) {
	with := func(listen, name string) error {
		_, err := Parse(fmt.Appendf(nil, `{"network_listen":%q,"network_names":["localhost",%q]}`, listen, name))
		return err
	}
	for _, listen := range []string{"0.0.0.0:8766", "192.168.1.5:8766"} {
		for _, ok := range []string{"192.168.1.20", "10.0.0.1", "172.16.0.9", "100.64.1.2", "127.0.0.1", "fd00::5", "nas", "10-0-0-1.example", "3com", "1.2.example"} {
			if err := with(listen, ok); err != nil {
				t.Errorf("%s with %s: %v", ok, listen, err)
			}
		}
		for _, no := range []string{"203.0.113.7", "8.8.8.8", "2001:db8::9", "0.0.0.0", "::", "169.254.3.4", "fe80::1", // not private
			"192.168.1.300", "192.168.1", "192.168.1.20.4", "192.168.001.020", // mistakes
			"::ffff:192.168.1.20", "FD00::5", "fd00:0::5", // another spelling than clients use
			"192.168.1.20:8766", "192.168.1.0/24", "[fd00::5]", "fd00::5%eth0", "https://192.168.1.20"} {
			err := with(listen, no)
			if err == nil || !strings.Contains(err.Error(), strconv.Quote(no)) || !strings.Contains(err.Error(), "nor a private address") {
				t.Errorf("%s with %s: %v", no, listen, err)
			}
		}
	}
}
