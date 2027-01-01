package config

import "testing"

func TestRoutedAddress(t *testing.T) {
	for cidr, want := range map[string]string{
		"172.30.0.0/16": "172.30.255.50",
		"10.42.0.0/16":  "10.42.255.50",
		"fd00::/64":     "",
		"garbage":       "",
	} {
		if got := RoutedAddressFor(cidr); got != want {
			t.Errorf("RoutedAddressFor(%q) = %q, want %q", cidr, got, want)
		}
	}
}

func TestValidateRoutedAddress(t *testing.T) {
	for cidr, ok := range map[string]bool{
		"172.30.0.0/16":   true,
		"172.30.0.0/12":   true, // wider than /16 still contains x.y.255.50
		"172.30.0.0/24":   false,
		"172.30.128.0/17": true,
		"172.30.0.0/17":   false,
	} {
		c := &Config{}
		c.Network.KindBridgeCIDR = cidr
		if err := validateRoutedAddress(c); (err == nil) != ok {
			t.Errorf("%s: err=%v, want ok=%v", cidr, err, ok)
		}
	}
}
