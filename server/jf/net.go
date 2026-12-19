// Port of the parts of src/Jellyfin.Networking/Manager/NetworkManager.cs
// that authorization uses (IsInLocalNetwork, ShouldAllowServerAccess) and
// Jellyfin.Api/Middleware/IPBasedAccessValidationMiddleware.cs.
package jf

import (
	"net"
	"net/netip"
	"strings"
)

// defaultLAN is NetworkManager.InitializeLan's fallback when
// LocalNetworkSubnets is empty (private ranges), plus link-local, which
// a LAN client without DHCP uses. Loopback is always local.
var defaultLAN = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16",
	"fc00::/7", "fec0::/10", "fe80::/10"}

func hostOnly(addr string) string {
	if addr == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return strings.Trim(addr, "[]")
}

// networkConfig is the subset of NetworkConfiguration the access checks read.
type networkConfig struct {
	EnableRemoteAccess        bool     `json:"EnableRemoteAccess"`
	LocalNetworkSubnets       []string `json:"LocalNetworkSubnets"`
	RemoteIPFilter            []string `json:"RemoteIPFilter"`
	IsRemoteIPFilterBlacklist bool     `json:"IsRemoteIPFilterBlacklist"`
}

func loadNetworkConfig() networkConfig {
	nc := networkConfig{EnableRemoteAccess: true}
	_ = NamedConfig("network", &nc)
	return nc
}

func parseAddr(addr string) (netip.Addr, bool) {
	h := hostOnly(addr)
	if h == "" {
		return netip.Addr{}, false
	}
	if i := strings.IndexByte(h, '%'); i >= 0 { // IPv6 zone
		h = h[:i]
	}
	ip, err := netip.ParseAddr(h)
	if err != nil {
		return netip.Addr{}, false
	}
	return ip.Unmap(), true
}

// IsLocalAddress is NetworkManager.IsInLocalNetwork for addr (ip or
// ip:port): loopback, or inside LocalNetworkSubnets (default: the private
// ranges) and not in an excluded ("!"-prefixed) subnet. An empty or
// unparsable address is not local: requests on the DynApp-authenticated
// loopback port carry no address, and Ctx.IsLocal handles them.
func IsLocalAddress(addr string) bool {
	ip, ok := parseAddr(addr)
	if !ok {
		return strings.EqualFold(hostOnly(addr), "localhost")
	}
	return isInLocalNetwork(ip, loadNetworkConfig())
}

func isInLocalNetwork(ip netip.Addr, nc networkConfig) bool {
	if ip.IsLoopback() {
		return true
	}
	var lan, excluded []string
	for _, s := range nc.LocalNetworkSubnets {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "!") {
			excluded = append(excluded, strings.TrimSpace(s[1:]))
		} else if s != "" {
			lan = append(lan, s)
		}
	}
	if !anyValidSubnet(lan) {
		lan = defaultLAN
	}
	return inSubnets(ip, lan) && !inSubnets(ip, excluded)
}

func anyValidSubnet(list []string) bool {
	for _, s := range list {
		if _, ok := parseSubnet(s); ok {
			return true
		}
	}
	return false
}

func parseSubnet(s string) (netip.Prefix, bool) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "/") {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return netip.Prefix{}, false
		}
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, false
	}
	if p.Addr().Is4In6() {
		p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
	}
	return p.Masked(), true
}

func inSubnets(ip netip.Addr, subnets []string) bool {
	for _, s := range subnets {
		if p, ok := parseSubnet(s); ok && p.Contains(ip) {
			return true
		}
	}
	return false
}

// ShouldAllowServerAccess is NetworkManager.ShouldAllowServerAccess:
// LAN clients always; remote clients only with EnableRemoteAccess and
// when RemoteIPFilter (allow list, or block list with
// IsRemoteIPFilterBlacklist) lets them in. An address that cannot be
// parsed is treated as remote.
func ShouldAllowServerAccess(addr string) bool {
	nc := loadNetworkConfig()
	ip, ok := parseAddr(addr)
	if ok && isInLocalNetwork(ip, nc) {
		return true
	}
	if !nc.EnableRemoteAccess {
		return false
	}
	var filter []string
	for _, s := range nc.RemoteIPFilter {
		if strings.TrimSpace(s) != "" {
			filter = append(filter, s)
		}
	}
	if len(filter) == 0 {
		return true
	}
	matches := ok && inSubnets(ip, filter)
	if nc.IsRemoteIPFilterBlacklist {
		return !matches
	}
	return matches
}
