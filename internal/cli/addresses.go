package cli

import (
	"net"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/config"
)

// localAddress is one address of this computer, and the network connection
// ("interface") it is on, such as "eth0", "Wi-Fi" or "tailscale0".
type localAddress struct {
	ip net.IP
	on string
}

// localAddresses is this computer's addresses; tests replace it.
var localAddresses = func() ([]localAddress, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var found []localAddress
	for _, i := range interfaces {
		addresses, err := i.Addrs()
		if err != nil {
			continue // it went away while we looked
		}
		for _, a := range addresses {
			if network, ok := a.(*net.IPNet); ok {
				found = append(found, localAddress{network.IP, i.Name})
			}
		}
	}
	return found, nil
}

// privateAddresses are the addresses of this computer that network_listen would
// accept, so the person can pick one instead of looking it up. Its own
// 127.0.0.1 is left out: no other computer reaches that.
func privateAddresses() []localAddress {
	addresses, err := localAddresses()
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(addresses, func(a localAddress) bool {
		return a.ip.IsLoopback() || !config.Private(a.ip)
	})
}

// anyIPAddresses are those of them that any IP serves: IPv4 only.
func anyIPAddresses() []string {
	var found []string
	for _, a := range privateAddresses() {
		if a.ip.To4() != nil && !slices.Contains(found, a.ip.String()) {
			found = append(found, a.ip.String())
		}
	}
	return found
}

// publicAddresses are the IPv4 addresses of this computer that are on the
// internet: with any IP, Fipni's port is open there too, and Fipni hangs up on
// whoever tries it.
func publicAddresses() []string {
	addresses, err := localAddresses()
	if err != nil {
		return nil
	}
	var found []string
	for _, a := range addresses {
		if a.ip.To4() != nil && a.ip.IsGlobalUnicast() && !config.Private(a.ip) {
			found = append(found, a.ip.String())
		}
	}
	return found
}

// sayNetwork is what "serve" says about the address for other computers.
func (e env) sayNetwork(settings config.Config, places []string, certificate string) {
	anyIP := config.AnyIP(settings.NetworkListen)
	if anyIP {
		e.say("network_any")
	}
	if len(places) > 0 {
		e.say("network_on", "https://"+strings.Join(places, ", https://"), certificate)
	} else {
		e.say("network_nowhere", certificate)
	}
	if anyIP {
		e.sayPublic()
	}
}

// sayPublic warns, with any IP, that this computer has an address on the
// internet. A warning, not a refusal (the maintainer's choice, 2026-12-22): a
// laptop can be given one by the network it is on today.
func (e env) sayPublic() {
	if public := publicAddresses(); len(public) > 0 {
		e.say("network_public", strings.Join(public, ", "))
	}
}

// networkPlaces are where other computers find Fipni, each with its port: the
// one address in network_listen or, with any IP, every name in network_names and
// every private IPv4 address this computer has now. port is the one it listens
// on. "serve", "web" and the setup page's link all use it, so they name the same
// places.
func networkPlaces(settings config.Config, port string) []string {
	host, _, err := net.SplitHostPort(settings.NetworkListen)
	if err != nil {
		return nil // there is no network address
	}
	hosts := []string{host}
	if config.AnyIP(settings.NetworkListen) {
		// An address can be in both: it is named once.
		hosts = slices.Clone(settings.NetworkNames)
		for _, ip := range anyIPAddresses() {
			if !slices.Contains(hosts, ip) {
				hosts = append(hosts, ip)
			}
		}
	}
	var places []string
	for _, host := range hosts {
		places = append(places, net.JoinHostPort(host, port))
	}
	return places
}
