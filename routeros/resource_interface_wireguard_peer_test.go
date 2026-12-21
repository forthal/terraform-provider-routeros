package routeros

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/interface/wireguard/peers", "routeros_interface_wireguard_peer"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceWireguardPeerConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceWireguardPeerAddress),
							resource.TestCheckResourceAttr(testInterfaceWireguardPeerAddress, "interface", "wg1"),
						),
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
						Config: testAccInterfaceWireguardPeerConfigWith(`client_allowed_address = ["10.1.0.0/24", "10.2.0.0/24"]`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceWireguardPeerAddress, "client_allowed_address.#", "2"),
							resource.TestCheckResourceAttr(testInterfaceWireguardPeerAddress, "client_allowed_address.1", "10.2.0.0/24"),
							testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-allowed-address", "10.1.0.0/24,10.2.0.0/24"),
						),
					},
				},
			})

		})
	}
}

// A state written by 2.2.0, where client_allowed_address was a string, is
// upgraded to a list without a change, set or not.
func TestAccInterfaceWireguardPeerTest_stateUpgrade(t *testing.T) {
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")

	testCases := []struct {
		name, oldAttrs, newAttrs string
	}{
		{"set", `client_allowed_address = "10.1.0.0/24,10.2.0.0/24"`, `client_allowed_address = ["10.1.0.0/24", "10.2.0.0/24"]`},
		{"unset", ``, ``},
	}

	for _, name := range testNames {
		for _, tc := range testCases {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					CheckDestroy: testCheckResourceDestroy("/interface/wireguard/peers", "routeros_interface_wireguard_peer"),
					Steps: []resource.TestStep{
						{
							ExternalProviders: map[string]resource.ExternalProvider{
								"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
							},
							Config: testAccInterfaceWireguardPeerConfigWith(tc.oldAttrs),
						},
						{
							ProviderFactories: testAccProviderFactories,
							Config:            testAccInterfaceWireguardPeerConfigWith(tc.newAttrs),
							PlanOnly:          true,
						},
						{
							ProviderFactories: testAccProviderFactories,
							Config:            testAccInterfaceWireguardPeerConfigWith(`client_allowed_address = ["10.3.0.0/24"]`),
							Check: testCheckRouterItemAttr(testInterfaceWireguardPeerAddress, "/interface/wireguard/peers",
								"client-allowed-address", "10.3.0.0/24"),
						},
					},
				})
			})
		}
	}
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
