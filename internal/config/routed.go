package config

import (
	"fmt"
	"net"
)

// routedAddressSuffix is the last two octets of the VM's routed address, beside
// the DNS containers' x.y.255.52/.53 and equally far from MetalLB's pools
// (x.y.<num>.*) and from where Docker's IPAM starts (x.y.0.2).
const routedAddressSuffix = "255.50"

// RoutedAddress is an address inside network.kindBridgeCIDR that the VM owns on
// its loopback interface. The Mac reaches it through the host route to the kind
// network, so it is routed traffic, which macOS Local Network Privacy does not
// police (the VM's own lima0 IP is on a directly attached network, which it
// does). Kubeconfigs point at it in direct mode; every port Docker publishes in
// the VM answers on it too. It never changes, unlike the lima0 IP.
func (c *Config) RoutedAddress() string { return RoutedAddressFor(c.Network.KindBridgeCIDR) }

// RoutedAddressFor is RoutedAddress for a bare kind CIDR.
func RoutedAddressFor(kindCIDR string) string { return kindNetIP(kindCIDR, routedAddressSuffix) }

// validateRoutedAddress requires the routed address to sit inside the kind
// network, which in practice means a /16: the host route covers the kind
// network and nothing else.
func validateRoutedAddress(c *Config) error {
	_, cidr, err := net.ParseCIDR(c.Network.KindBridgeCIDR)
	if err != nil {
		return nil // reported by the CIDR check itself
	}
	if ip := net.ParseIP(c.RoutedAddress()); ip == nil || !cidr.Contains(ip) {
		return fmt.Errorf("network.kindBridgeCIDR %s must be an IPv4 /16 (e.g. %s): marina gives the VM the routed address x.y.255.50 inside it, which kubeconfigs use",
			c.Network.KindBridgeCIDR, DefaultKindCIDR)
	}
	return nil
}
