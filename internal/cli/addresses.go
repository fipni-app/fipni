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
	return addressesOn(interfaces, (*net.Interface).Addrs), nil
}

// addressesOn is the addresses that these network connections have. One that is
// turned off can keep its address, but no other computer finds Fipni there.
func addressesOn(interfaces []net.Interface, addressesOf func(*net.Interface) ([]net.Addr, error)) []localAddress {
	var found []localAddress
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addresses, err := addressesOf(&i)
		if err != nil {
			continue // it went away while we looked
		}
		for _, a := range addresses {
			if network, ok := a.(*net.IPNet); ok {
				found = append(found, localAddress{network.IP, i.Name})
			}
		}
	}
	return found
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

// sayNetwork is what "serve" says about the encrypted address.
func (e env) sayNetwork(settings config.Config, at places, certificate string) {
	anyIP := config.AnyIP(settings.NetworkListen)
	if anyIP {
		e.say("network_any")
	}
	if len(at.others) > 0 {
		e.say("network_on", "https://"+strings.Join(at.others, ", https://"), certificate)
	} else if anyIP {
		e.say("network_nowhere", certificate)
	}
	if len(at.here) > 0 {
		e.say("network_here", "https://"+strings.Join(at.here, ", https://"), certificate)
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

// places are where Fipni's encrypted address is found, each with its port.
type places struct {
	here   []string // by a program on this computer only: localhost and the like
	others []string // by other computers
}

// networkPlaces are those places: the one address in network_listen or, with any
// IP, every name in network_names and every private IPv4 address this computer has
// now. port is the one it listens on. "serve", "web" and the setup page's link all
// use it, so they name the same places.
//
// localhost is kept apart, because on another computer it is that computer: a
// one-time link opened there would give its code to whatever listens there. It is
// not left out: for a container it is in network_names, and there it is how the
// person's own computer reaches Fipni.
func networkPlaces(settings config.Config, port string) places {
	host, _, err := net.SplitHostPort(settings.NetworkListen)
	if err != nil {
		return places{} // there is no network address
	}
	hosts := []string{host}
	if config.AnyIP(settings.NetworkListen) {
		// Any IP does not listen on IPv6 (see config.AnyIP), so an IPv6 address in
		// network_names is not one that Fipni answers at. The certificate still
		// covers it, for a container whose computer passes one on.
		hosts = slices.DeleteFunc(slices.Clone(settings.NetworkNames), func(name string) bool {
			ip := net.ParseIP(name)
			return ip != nil && ip.To4() == nil
		})
		// An address can be in both: it is named once.
		for _, ip := range anyIPAddresses() {
			if !slices.Contains(hosts, ip) {
				hosts = append(hosts, ip)
			}
		}
	}
	var at places
	for _, host := range hosts {
		place := net.JoinHostPort(host, port)
		if onlyHere(host) {
			at.here = append(at.here, place)
		} else {
			at.others = append(at.others, place)
		}
	}
	return at
}

// onlyHere says whether a name or address always means the computer it is used
// on: localhost, a name that ends in .localhost, 127.0.0.1 and the like, or ::1.
func onlyHere(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || (ip != nil && ip.IsLoopback())
}
