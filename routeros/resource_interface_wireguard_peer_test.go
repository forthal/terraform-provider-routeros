package routeros

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testInterfaceWireguardPeerAddress = "routeros_interface_wireguard_peer.wg_peer"

func TestAccInterfaceWireguardPeerTest_basic(t *testing.T) {

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/wireguard/peers", "routeros_interface_wireguard_peer"),
				Steps: []resource.TestStep{
					{
						// The end of the line, as file() reads it, is no part of the key.
						Config: strings.Replace(testAccInterfaceWireguardPeerConfig(), `T0I="`, `T0I=\n"`, 1),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceWireguardPeerAddress),
							resource.TestCheckResourceAttr(testInterfaceWireguardPeerAddress, "interface", "wg1"),
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers", "public-key",
								"QxC+CTcrDdU5+ny0+2ChUH3NegTrwoVCv53TllI5T0I="),
						),
					},
					{
						Config:   testAccInterfaceWireguardPeerConfig(),
						PlanOnly: true,
					},
					{
						// RouterOS 7.25 takes client_mtu; earlier releases do not have it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testAccInterfaceWireguardPeerConfig(), `client_keepalive = "85s"`,
							"client_keepalive = \"85s\"\n\tclient_mtu       = 1400", 1),
						Check: resource.TestCheckResourceAttr(testInterfaceWireguardPeerAddress, "client_mtu", "1400"),
					},
					{
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testAccInterfaceWireguardPeerConfig(), `client_keepalive = "85s"`,
							"client_keepalive = \"85s\"\n\tclient_mtu       = 1380", 1),
						Check: testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers", "client-mtu", "1380"),
					},
					{
						// RouterOS adds /32 and /128 to a host; the plan after the apply is empty.
						Config: testAccInterfaceWireguardPeerConfigWith(`
	client_address         = ["10.1.0.2", "2001:db8::2"]
	client_allowed_address = ["10.1.0.0/24", "2001:db8::/64", "10.2.0.1"]
	client_dns             = ["10.1.0.1", "2001:db8::1"]`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-address", "10.1.0.2/32,2001:db8::2/128"),
							testCheckRouterItemValues(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-allowed-address", "10.1.0.0/24", "2001:db8::/64", "10.2.0.1/32"),
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-dns", "10.1.0.1,2001:db8::1"),
						),
					},
					{
						ResourceName:      testInterfaceWireguardPeerAddress,
						ImportState:       true,
						ImportStateVerify: true,
						// Imported as RouterOS writes them, with /32 and /128.
						ImportStateVerifyIgnore: []string{"client_address", "client_allowed_address"},
					},
					{
						// client_allowed_address is a set: another order is no change.
						Config: testAccInterfaceWireguardPeerConfigWith(`
	client_address         = ["10.1.0.2", "2001:db8::2"]
	client_allowed_address = ["10.2.0.1", "2001:db8::/64", "10.1.0.0/24"]
	client_dns             = ["10.1.0.1", "2001:db8::1"]`),
						PlanOnly: true,
					},
					{
						// The other two are lists, in order.
						Config: testAccInterfaceWireguardPeerConfigWith(`
	client_address         = ["2001:db8::2", "10.1.0.2"]
	client_allowed_address = ["10.2.0.1"]
	client_dns             = ["2001:db8::1", "10.1.0.1"]`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-address", "2001:db8::2/128,10.1.0.2/32"),
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-allowed-address", "10.2.0.1/32"),
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-dns", "2001:db8::1,10.1.0.1"),
						),
					},
					{
						// Left out, they stay on the router (ADR-0003, rule 8).
						Config: testAccInterfaceWireguardPeerConfig(),
						Check: testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
							"client-dns", "2001:db8::1,10.1.0.1"),
					},
					{
						Config: testAccInterfaceWireguardPeerConfigWith(`
	client_address         = []
	client_allowed_address = []
	client_dns             = []`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers", "client-address", ""),
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers", "client-allowed-address", ""),
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers", "client-dns", ""),
							testCheckList(testInterfaceWireguardPeerAddress, "client_dns"),
						),
					},
					{
						Config: testAccInterfaceWireguardPeerConfigWith("client_listen_port = 51999"),
						Check: testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
							"client-listen-port", "51999"),
					},
					{
						// Left out, the port stays on the router, also when another attribute
						// changes: RouterOS drops it with a write that lacks it.
						Config: testAccInterfaceWireguardPeerConfigWith(`comment = "a"`),
						Check: testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
							"client-listen-port", "51999"),
					},
					{
						Config: testAccInterfaceWireguardPeerConfigWith(`comment = "b"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-listen-port", "51999"),
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers", "comment", "b"),
						),
					},
					{
						// Removed on the router, a port that the configuration does not have is no
						// change, and the next update does not put it back.
						PreConfig: func() { testWireguardPeerUnsetPort(t) },
						Config:    testAccInterfaceWireguardPeerConfigWith(`comment = "b"`),
						PlanOnly:  true,
					},
					{
						Config: testAccInterfaceWireguardPeerConfigWith(`comment = "c"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckWireguardPeerNoPort,
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers", "comment", "c"),
						),
					},
					{
						Config: testAccInterfaceWireguardPeerConfigWith("client_listen_port = 51999"),
					},
					{
						// One that the configuration has shows in the plan, and an apply puts it back.
						PreConfig:          func() { testWireguardPeerUnsetPort(t) },
						Config:             testAccInterfaceWireguardPeerConfigWith("client_listen_port = 51999"),
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
					},
					{
						Config: testAccInterfaceWireguardPeerConfigWith("client_listen_port = 51999"),
						Check: testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
							"client-listen-port", "51999"),
					},
					{
						Config: testAccInterfaceWireguardPeerConfigWith("client_listen_port = 0"),
						Check:  testCheckWireguardPeerNoPort,
					},
				},
			})

		})
	}
}

// testWireguardPeerUnsetPort removes the client-listen-port of the peer of
// testAccInterfaceWireguardPeerConfig on the router. Releases before 7.25 cannot
// unset it: they take the set and keep the port, so it gets the value 0 there.
func testWireguardPeerUnsetPort(t *testing.T) {
	t.Helper()
	const path = "/interface/wireguard/peers"
	c := testAccProvider.Meta().(Client)
	peer := func() MikrotikItem {
		items, err := ReadItems(nil, path, c)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range *items {
			if item["public-key"] == "QxC+CTcrDdU5+ny0+2ChUH3NegTrwoVCv53TllI5T0I=" {
				return item
			}
		}
		t.Fatal("the peer is not on the router")
		return nil
	}
	item := peer()
	if wireguardPeerNoPort(item) {
		t.Fatal("the peer has no client-listen-port to remove")
	}
	change := MikrotikItem{"!client-listen-port": ""}
	if !testCheckMinVersion(t, "7.25") {
		change = MikrotikItem{"client-listen-port": "0"}
	}
	if _, err := UpdateItem(&ItemId{Id, item.GetID(Id)}, path, change, c); err != nil {
		t.Fatal(err)
	}
	if item := peer(); !wireguardPeerNoPort(item) {
		t.Fatalf("after %v the peer still has the client-listen-port %s", change, item["client-listen-port"])
	}
}

func wireguardPeerNoPort(peer MikrotikItem) bool {
	return peer["client-listen-port"] == "" || peer["client-listen-port"] == "0"
}

func testCheckWireguardPeerNoPort(s *terraform.State) error {
	var peer MikrotikItem
	if err := testCheckResourceExists(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers", &peer)(s); err != nil {
		return err
	}
	if !wireguardPeerNoPort(peer) {
		return fmt.Errorf("the peer has the client-listen-port %s, want none", peer["client-listen-port"])
	}
	return nil
}

// A state of a release, where the attributes were strings, needs no change with
// the same values as lists, or with none.
func TestAccInterfaceWireguardPeerTest_stateUpgrade(t *testing.T) {
	testAccListUpgradeFromRelease(t, "/interface/wireguard/peers", "routeros_interface_wireguard_peer",
		testAccInterfaceWireguardPeerConfigWith(`
	client_address         = "10.1.0.2/32,2001:db8::2/128"
	client_allowed_address = "10.1.0.0/24,10.2.0.0/24"`),
		testAccInterfaceWireguardPeerConfigWith(`
	client_address         = ["10.1.0.2/32", "2001:db8::2/128"]
	client_allowed_address = ["10.2.0.0/24", "10.1.0.0/24"]`),
		testAccInterfaceWireguardPeerConfigWith(`client_allowed_address = ["10.3.0.0/24"]`),
		testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
			"client-allowed-address", "10.3.0.0/24"))
}

func testAccInterfaceWireguardPeerConfig() string {
	return testAccInterfaceWireguardPeerConfigWith("")
}

func testAccInterfaceWireguardPeerConfigWith(attrs string) string {
	return providerConfig + `

resource "routeros_interface_wireguard_peer" "wg_peer" {
	allowed_address  = ["1.2.3.0/30"]
	interface        = "wg1"
	public_key       = "QxC+CTcrDdU5+ny0+2ChUH3NegTrwoVCv53TllI5T0I="
	client_keepalive = "85s"
` + attrs + `
}

`
}

func Test_resourceInterfaceWireguardPeerAllowedIPRegexp(t *testing.T) {
	type args struct {
		ip string
	}
	tests := []struct {
		name string
		args
		want bool
	}{
		{
			"empty",
			args{""},
			true,
		}, {
			"10.0.0.1",
			args{"10.0.0.1"},
			true,
		},
		{
			"10.0.0.1/32",
			args{"10.0.0.1/32"},
			true,
		},
		{
			"10.0.0.1/33",
			args{"10.0.0.1/33"},
			false,
		},
	}

	re := regexp.MustCompile(`^$|^(\b(?:(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.){3}(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)(/([1-2][0-9]|3[0-2]))?)$`)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := re.MatchString(tt.args.ip); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Test_resourceInterfaceWireguardPeerAllowedIPRegexp() = %v, want %v", got, tt.want)
			}
		})
	}
}
