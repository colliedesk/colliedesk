package netguard

import (
	"net"
	"net/url"
	"strings"
	"testing"
)

func TestBlockedCoversReservedAndTranslatedAddresses(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0",
		"198.18.0.1", "198.19.255.254", "192.0.0.8", "240.0.0.1", "255.255.255.255", "224.0.0.1",
		"::1", "::", "fe80::1", "fc00::1", "fd00:ec2::254", "ff02::1", "::ffff:10.0.0.1", "::ffff:127.0.0.1",
		"::127.0.0.1", "::a9fe:a9fe", "::10.0.0.1", "fec0::1", "100::1", "100:0:0:0:ffff::1",
		"64:ff9b::a9fe:a9fe", "64:ff9b:1::1", "2002:a9fe:a9fe::1", "2001:0:4136:e378::1", "2001:db8::1",
	}
	for _, address := range blocked {
		if !Blocked(net.ParseIP(address)) {
			t.Errorf("%s is not blocked", address)
		}
	}
	for _, address := range []string{"8.8.8.8", "52.95.110.1", "2606:4700::1111", "2a00:1450:4001::1"} {
		if Blocked(net.ParseIP(address)) {
			t.Errorf("public address %s is blocked", address)
		}
	}
}

func TestControlRefusesNameThatResolvedToPrivateAddress(t *testing.T) {
	if err := Control(nil)("tcp", "10.0.0.5:443", nil); err == nil {
		t.Fatal("a dial to a private address was allowed")
	}
	if err := Control(nil)("tcp", "8.8.8.8:443", nil); err != nil {
		t.Fatalf("a public address was refused: %v", err)
	}
	if err := Control(map[string]bool{"127.0.0.1:9": true})("tcp", "127.0.0.1:9", nil); err != nil {
		t.Fatalf("an explicitly allowed address was refused: %v", err)
	}
}

// A customer can open only an address on the public internet: the default http://localhost:8080, a
// .localhost name, a private, loopback or reserved address, or no address at all is none.
func TestPublicOriginIsAnAddressACustomerCanOpen(t *testing.T) {
	for origin, want := range map[string]bool{
		"https://help.acme.example": true, "http://support.acme.example:8080": true, "https://93.184.216.34": true,
		"": false, "http://localhost:8080": false, "https://app.localhost": false, "http://127.0.0.1:8080": false, "http://192.168.1.20": false,
		"http://10.0.0.5:8080": false, "http://[::1]:8080": false, "http://0.0.0.0": false, "not a url": false, "ftp://help.acme.example": false,
	} {
		if got := PublicOrigin(origin); got != want {
			t.Errorf("PublicOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
}

// A server the operator runs on a network of its own (or a test) may link to its private address.
func TestLinkableOriginTakesAPrivateAddressOnAPrivateNetworkOnly(t *testing.T) {
	for origin, want := range map[string][2]bool{
		"http://10.0.0.5:8080": {false, true}, "http://192.168.1.20": {false, true}, "https://help.acme.example": {true, true},
		// This machine is no address a customer opens, on any network.
		"http://localhost:8080": {false, false}, "http://127.0.0.1:8080": {false, false}, "http://[::1]:8080": {false, false},
		"http://0.0.0.0:8080": {false, false}, "https://app.localhost": {false, false}, "": {false, false}, "ftp://10.0.0.5": {false, false},
	} {
		for i, private := range []bool{false, true} {
			expect := want[i]
			if e2eLoopbackOrigin && private && strings.Contains(origin, "://") && !strings.HasPrefix(origin, "ftp") && !want[1] {
				// An end-to-end build links to its own 127.0.0.1 servers (e2e_origin.go).
				expect = true
			}
			if got := LinkableOrigin(origin, private); got != expect {
				t.Errorf("LinkableOrigin(%q, %v) = %v, want %v", origin, private, got, expect)
			}
		}
	}
}

func TestCheckURLSaysWhyAnAddressMayNotBeDialled(t *testing.T) {
	for address, want := range map[string][2]bool{ // blocked, insecure
		"https://hooks.example.com/x": {false, false},
		"http://hooks.example.com/x":  {false, true},
		"https://127.0.0.1/x":         {true, false},
		"http://localhost:5678/x":     {true, true},
		"https://n8n.localhost/x":     {true, false},
		"https://169.254.169.254/":    {true, false},
		"https://[::1]/":              {true, false},
		"https://10.0.0.5/":           {true, false},
	} {
		parsed, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		blocked, insecure := CheckURL(parsed)
		if blocked != want[0] || insecure != want[1] {
			t.Errorf("%s: blocked=%v insecure=%v, want %v %v", address, blocked, insecure, want[0], want[1])
		}
	}
}
