// Package config reads the settings file, config.json, in the data folder. The
// file is optional. The setup wizard (M10) will only fill it in.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Config holds the settings.
type Config struct {
	// Listen is the address and port for agents on this computer.
	Listen string `json:"listen"`
	// NetworkListen is a second address, for agents on other computers. It is
	// always encrypted. Empty (the default) means Fipni is not on the network.
	// It is one private address of this computer, or 0.0.0.0 for any IP: every
	// IPv4 address it has, also those it gets later (see AnyIP).
	NetworkListen string `json:"network_listen"`
	// NetworkNames are host names that other computers use to reach this one,
	// or private addresses of it that Fipni cannot see itself, as in a container.
	// The certificate covers them and the address in NetworkListen. With any
	// IP, it covers the private addresses this computer had when it was made.
	NetworkNames []string `json:"network_names"`
	// DepthWarning is the folder depth at which Fipni starts warning.
	DepthWarning int `json:"depth_warning"`
	// BackupDir is where backups go, as a full path. Empty means a folder
	// named like the data folder with "-backups" added, next to it.
	BackupDir string `json:"backup_dir"`
	// BackupEvery is the time between scheduled backups, such as "24h" or
	// "6h", or "off".
	BackupEvery string `json:"backup_every"`
	// BackupKeep is how many scheduled backups are kept.
	BackupKeep int `json:"backup_keep"`
	// SourceMaxAgeDays is when a page's source counts as old on the health
	// page: this many days after the day it was last checked (M9).
	SourceMaxAgeDays int `json:"source_max_age_days"`
	// TodoStaleDays is when an unfinished to-do (open or taken) counts as
	// stale in the tidy-up check: this many days after its last change (M12).
	TodoStaleDays int `json:"todo_stale_days"`

	// The safety settings. Only a person sets them, by editing this file or on
	// the web page's Settings, which asks for the web password: no REST or MCP
	// route changes settings.

	// ApprovalFor is which agent changes wait for a person's approval; see
	// the Approval... values.
	ApprovalFor string `json:"approval_for"`
	// AgentsMayStop lets an agent pull the kill switch. Only a person can
	// release it, whatever this says.
	AgentsMayStop bool `json:"agents_may_stop"`
	// BrakeWindow and BrakeChanges are the runaway brake: an agent may make
	// at most BrakeChanges changes within BrakeWindow (such as "10m"); the
	// next one stops it until a person resumes it. BrakeWindow "off" turns
	// the brake off.
	BrakeWindow  string `json:"brake_window"`
	BrakeChanges int    `json:"brake_changes"`

	// The optional AI helper (M11). Like the safety settings, only a person
	// sets them: turning it on sends page text to the model's server, which
	// is a privacy choice. It is off unless AIURL is set.

	// AIURL is the model server's address, such as "http://127.0.0.1:1234";
	// Fipni adds the path ("/v1/embeddings") itself. Empty, the default,
	// means the helper is off and Fipni sends page text nowhere.
	AIURL string `json:"ai_url"`
	// AIModel is the name of the embedding model on that server. It is
	// needed when AIURL is set, and kept but unused when it is not, so the
	// helper can be turned off by emptying AIURL alone.
	AIModel string `json:"ai_model"`

	// TrustedProxies are the addresses (such as "127.0.0.1") or small ranges
	// (such as "10.0.0.8/30") of reverse proxies in front of Fipni, not of the
	// network the browsers are on. Only a request
	// that comes straight from one of them may say, in X-Forwarded-For or
	// X-Real-IP, which browser it carries, and in X-Forwarded-Proto whether that
	// browser's connection is encrypted; the web page's login lockout then
	// counts that browser's address. From anywhere else those headers are
	// ignored, so a browser cannot claim another address to get round the
	// lockout. And only a request from one of them may reach MCP at
	// 127.0.0.1 under another host name, the proxy's (mcpHost in
	// internal/server). Empty, the default, trusts none. Only a person sets it.
	TrustedProxies []string `json:"trusted_proxies"`
}

// Proxies returns TrustedProxies as address ranges; a single address is a
// range of one. Parse has checked them.
func (c Config) Proxies() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range c.TrustedProxies {
		if prefix, err := parseProxy(p); err == nil {
			out = append(out, prefix)
		}
	}
	return out
}

// parseProxy reads one entry of trusted_proxies: an address, or a range
// written with "/". An IPv4 address written as IPv6 ("::ffff:10.0.0.1")
// counts as the IPv4 one.
func parseProxy(entry string) (netip.Prefix, error) {
	if strings.Contains(entry, "/") {
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return netip.Prefix{}, err
		}
		if addr := prefix.Addr(); addr.Is4In6() && prefix.Bits() >= 96 {
			return netip.PrefixFrom(addr.Unmap(), prefix.Bits()-96).Masked(), nil
		}
		return prefix.Masked(), nil
	}
	addr, err := netip.ParseAddr(entry)
	if err != nil || addr.Zone() != "" {
		return netip.Prefix{}, i18n.Err("err_config_trusted_proxy", entry)
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// AIOn says whether the AI helper is on: only when the person set ai_url.
func (c Config) AIOn() bool { return c.AIURL != "" }

// CheckAI checks the AI helper's settings. The address must be a plain http
// or https address with no path: a name and password in it, or anything
// after the address, is refused, because Fipni shows the address at startup
// and keeps no credential for the helper (M11: no online service, so no key).
func (c Config) CheckAI() error {
	if c.AIURL == "" {
		return nil
	}
	u, err := url.Parse(c.AIURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Opaque != "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return i18n.Err("err_config_ai_url")
	}
	if strings.TrimSpace(c.AIModel) == "" || strings.ContainsFunc(c.AIModel, unicode.IsControl) {
		return i18n.Err("err_config_ai_model")
	}
	return nil
}

// AIAddress is ai_url without a closing "/", ready for Fipni to add a path to.
func (c Config) AIAddress() string { return strings.TrimSuffix(c.AIURL, "/") }

// AIHere says whether ai_url names this computer itself (localhost or a
// loopback address such as 127.0.0.1 or ::1), so page text stays on it.
// Any other address, even one on the home network, counts as elsewhere: the
// warnings then say that page text leaves this computer.
func (c Config) AIHere() bool {
	u, err := url.Parse(c.AIURL)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// The values of approval_for.
const (
	// ApprovalOthersPages: changing or trashing a page that another active
	// agent owns needs approval. An agent's own pages need none.
	ApprovalOthersPages = "others_pages"
	// ApprovalAllChanges: every change by an agent needs approval.
	ApprovalAllChanges = "all_changes"
	// ApprovalNothing: no change needs approval. Not recommended.
	ApprovalNothing = "nothing"
)

// The runaway brake's window can be from one minute to one day.
const (
	minBrakeWindow = time.Minute
	maxBrakeWindow = 24 * time.Hour
)

// Brake returns the runaway brake's window and limit; a window of 0 means the
// brake is off.
func (c Config) Brake() (window time.Duration, changes int, err error) {
	if c.BrakeChanges < 1 {
		return 0, 0, i18n.Err("err_config_brake_changes")
	}
	if c.BrakeWindow == "off" {
		return 0, c.BrakeChanges, nil
	}
	window, err = time.ParseDuration(c.BrakeWindow)
	if err != nil || window < minBrakeWindow || window > maxBrakeWindow {
		return 0, 0, i18n.Err("err_config_brake_window",
			minBrakeWindow, maxBrakeWindow, c.BrakeWindow)
	}
	return window, c.BrakeChanges, nil
}

const minBackupInterval = time.Minute

// Interval is the time between scheduled backups; 0 means they are off.
func (c Config) Interval() (time.Duration, error) {
	if c.BackupEvery == "off" {
		return 0, nil
	}
	every, err := time.ParseDuration(c.BackupEvery)
	if err != nil || every < minBackupInterval {
		return 0, i18n.Err("err_config_backup_every", minBackupInterval, c.BackupEvery)
	}
	return every, nil
}

// BackupFolder is where this data folder's backups go.
func (c Config) BackupFolder(dataDir string) (string, error) {
	if c.BackupDir != "" {
		return filepath.Clean(c.BackupDir), nil
	}
	absolute, err := filepath.Abs(dataDir)
	return absolute + "-backups", err
}

// Default returns the settings used when the file does not set them.
func Default() Config {
	return Config{Listen: "127.0.0.1:8765", DepthWarning: 10, BackupEvery: "24h", BackupKeep: 14, SourceMaxAgeDays: 180, TodoStaleDays: 30,
		ApprovalFor: ApprovalOthersPages, AgentsMayStop: true, BrakeWindow: "10m", BrakeChanges: 60}
}

// FileName is the settings file's name in the data folder.
const FileName = "config.json"

// Load reads config.json from the data folder. A mistyped setting name is an
// error, so that a typo cannot silently do nothing.
func Load(dir string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	return Parse(data)
}

// MaxTodoStaleDays is about a hundred years. Far more than that does not fit in
// the time Go counts back with, and then every to-do would count as stale.
const MaxTodoStaleDays = 36500

// Parse reads the settings in data, the contents of a config.json, with the
// same checks as Load. The setup wizard checks what it would write with it.
func Parse(data []byte) (Config, error) {
	c := Default()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		// The likeliest mistake: a setting's name mistyped. Go's own message
		// for it is in English only.
		if field, found := strings.CutPrefix(err.Error(), "json: unknown field "); found {
			return c, i18n.Err("err_config_unknown", field)
		}
		return c, i18n.Err("err_config_file", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return c, i18n.Err("err_config_extra")
	}
	if c.DepthWarning < 1 {
		return c, i18n.Err("err_config_depth")
	}
	if c.BackupKeep < 1 {
		return c, i18n.Err("err_config_keep")
	}
	if c.SourceMaxAgeDays < 1 {
		return c, i18n.Err("err_config_source_age")
	}
	if c.TodoStaleDays < 1 || c.TodoStaleDays > MaxTodoStaleDays {
		return c, i18n.Err("err_config_todo_stale", MaxTodoStaleDays)
	}
	if c.BackupDir != "" && !filepath.IsAbs(c.BackupDir) {
		return c, i18n.Err("err_config_backup_dir")
	}
	if _, err := c.Interval(); err != nil {
		return c, err
	}
	switch c.ApprovalFor {
	case ApprovalOthersPages, ApprovalAllChanges, ApprovalNothing:
	default:
		return c, i18n.Err("err_config_approval_for",
			ApprovalOthersPages, ApprovalAllChanges, ApprovalNothing, c.ApprovalFor)
	}
	if _, _, err := c.Brake(); err != nil {
		return c, err
	}
	if err := c.CheckAI(); err != nil {
		return c, err
	}
	for _, p := range c.TrustedProxies {
		prefix, err := parseProxy(p)
		if err != nil {
			return c, i18n.Err("err_config_trusted_proxy", p)
		}
		if prefix.Bits() == 0 { // every address there is, however it was written
			return c, i18n.Err("err_config_proxy_everyone", p)
		}
	}
	if c.NetworkListen == "" {
		if len(c.NetworkNames) > 0 {
			return c, i18n.Err("err_config_names_need_network")
		}
	} else if err := CheckNetwork(c.NetworkListen); err != nil {
		return c, err
	}
	for _, name := range c.NetworkNames {
		if !networkName(name) {
			return c, i18n.Err("err_config_bad_name", name)
		}
	}
	return c, CheckLocal(c.Listen)
}

var (
	hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	// numbers is what is meant as an IPv4 address, right or wrong.
	numbers = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)
)

// networkName says whether network_names may hold this: a host name, or a private
// address, written the usual way. Fipni puts the addresses it has in the
// certificate by itself, but in a container it sees only the container's: there
// the person gives the computer's own. An address with a mistake in it, such as
// 192.168.1.300, would pass for a host name, so it is refused by its looks.
func networkName(name string) bool {
	if ip := net.ParseIP(name); ip != nil {
		return Private(ip) && ip.String() == name
	}
	return hostName.MatchString(name) && len(name) <= 253 && !numbers.MatchString(name)
}

// sharedRange is the "carrier" address range, which Tailscale uses.
var sharedRange = net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// Private says whether an address belongs to a private network: at home or in
// an office, an overlay network such as Tailscale, or this computer itself. All
// that is asked about addresses goes by it: which one network_listen takes, which
// ones the setup wizard offers and the certificate covers, and, with any IP,
// which connections are let in.
func Private(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || sharedRange.Contains(ip)
}

// anyIP is the one way to write "every IPv4 address" in network_listen.
const anyIP = "0.0.0.0"

// AnyIP says whether an address, with its port, is every IPv4 address of this
// computer. A public one may be among them, so whoever listens there must turn
// away what comes from the internet (server.ListenNetwork does).
//
// There is no such choice for IPv6. Most computers have a public IPv6 address
// besides their private IPv4 one, and a client that finds both under one name
// often tries IPv6 first. If Fipni took that connection and hung up, curl and
// Python would give up; with nothing listening there, they go on to IPv4.
func AnyIP(address string) bool {
	host, _, err := net.SplitHostPort(address)
	return err == nil && host == anyIP
}

// CheckNetwork accepts one specific private address (see Private), or 0.0.0.0
// for any IP. Public internet addresses are refused: Fipni is private by default.
func CheckNetwork(address string) error {
	ip, err := splitAddress(address)
	if err != nil {
		return err
	}
	if AnyIP(address) {
		return nil
	}
	if ip.Equal(net.IPv6unspecified) {
		return i18n.Err("err_config_network_ipv6", address)
	}
	if ip == nil || !Private(ip) {
		return i18n.Err("err_config_network_listen", address)
	}
	return nil
}

func splitAddress(address string) (net.IP, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, i18n.Err("err_listen_address", address, err)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return nil, i18n.Err("err_listen_port", address)
	}
	return net.ParseIP(host), nil
}

// CheckLocal makes sure the unencrypted address can only be reached from this
// computer.
func CheckLocal(address string) error {
	ip, err := splitAddress(address)
	if err != nil {
		return err
	}
	if ip == nil || !ip.IsLoopback() {
		return i18n.Err("err_listen_local", address)
	}
	return nil
}
