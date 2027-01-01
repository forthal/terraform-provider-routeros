package routeros

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// interfaceWordItems are configurations with the words of interfaceWords.
var interfaceWordItems = []struct{ path, resource, lines, attribute, word string }{
	{"/caps-man/access-list", "routeros_capsman_access_list", `interface = "any"`, "interface", "any"},
	{"/interface/bonding", "routeros_interface_bonding", `name = "words"
  slaves = ["ether3", "ether4"]`, "primary", "none"},
	{"/interface/wifi/access-list", "routeros_wifi_access_list", `interface = "any"`, "interface", "any"},
	{"/interface/wifi/configuration", "routeros_wifi_configuration", `name = "words"
  security = { owe_transition_interface = "auto" }`, "security.owe_transition_interface", "auto"},
	{"/interface/wifi/network", "routeros_wifi_network", `disabled = true
  security_owe_transition_interface = "auto"`, "security_owe_transition_interface", "auto"},
	{"/interface/wifi/security", "routeros_wifi_security", `name = "words"
  owe_transition_interface = "auto"`, "owe_transition_interface", "auto"},
	{"/interface/wireless/access-list", "routeros_interface_wireless_access_list", `interface = "any"`, "interface", "any"},
	{"/ip/smb", "routeros_ip_smb", `interfaces = ["all"]`, "interfaces.0", "all"},
	{"/routing/igmp-proxy/interface", "routeros_routing_igmp_proxy_interface", `interface = "all"
  disabled = true`, "interface", "all"}, // RouterOS can hang when one that is on goes.
	{"/tool/graphing/interface", "routeros_tool_graphing_interface", `interface = "all"`, "interface", "all"},
	// Not on a router: it has an item for all interfaces, and the test routers have no radio.
	{"/ipv6/nd", "routeros_ipv6_neighbor_discovery", `interface = "all"`, "interface", "all"},
	{"/interface/wifi", "routeros_wifi", `name = "words"
  security = { owe_transition_interface = "auto" }`, "security.owe_transition_interface", "auto"},
}

// interfaceWordSteps write the words, and another field. The plan after each step has no change.
func interfaceWordSteps(left ...string) []resource.TestStep {
	config := func(second bool) (string, resource.TestCheckFunc) {
		var b strings.Builder
		var checks []resource.TestCheckFunc
		for _, i := range interfaceWordItems {
			if slices.Contains(left, i.path) {
				continue
			}
			other := fmt.Sprintf(`comment = "second: %v"`, second)
			switch i.resource { // They have no comment.
			case "routeros_tool_graphing_interface":
				other = fmt.Sprintf("disabled = %v", second)
			case "routeros_routing_igmp_proxy_interface":
				other = fmt.Sprintf("threshold = %d", map[bool]int{false: 2, true: 3}[second])
			}
			fmt.Fprintf(&b, "\nresource %q \"words\" {\n  %s\n  %s\n}\n", i.resource, i.lines, other)
			checks = append(checks, resource.TestCheckResourceAttr(i.resource+".words", i.attribute, i.word))
		}
		return providerConfig + b.String(), resource.ComposeAggregateTestCheckFunc(checks...)
	}
	var steps []resource.TestStep
	for _, second := range []bool{false, true} {
		text, check := config(second)
		steps = append(steps, resource.TestStep{Config: text, Check: check}, resource.TestStep{RefreshState: true, Check: check})
	}
	return steps
}

func TestAccInterfaceWords(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					c, closeClient, err := testRouterClient()
					if err != nil {
						t.Fatal(err)
					}
					defer closeClient()
					(&lifecycleRun{lifecycle: lifecycle{needs: needs{pkg: "wireless"}}}).require(t, c)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bonding", "routeros_interface_bonding"),
				Steps:                    interfaceWordSteps("/ipv6/nd", "/interface/wifi"),
			})
		})
	}
}

// The same on a router whose words have no name.
func TestInterfaceWordsShownEmpty(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	if os.Getenv(resource.EnvTfAcc) != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	for _, i := range interfaceWordItems {
		field := cmp.Or(attributeFields(Provider().ResourcesMap[i.resource].Schema)[i.attribute], strings.TrimSuffix(SnakeToKebab(i.attribute), ".0"))
		if interfaceWords[i.path][field] != i.word {
			t.Errorf("%s %s: %s is no word of interfaceWords", i.path, field, i.word)
		}
	}
	if len(interfaceWordItems) != len(interfaceWords) {
		t.Errorf("%d configurations for %d menus", len(interfaceWordItems), len(interfaceWords))
	}
	f := testFakeRouter(t, &lifecycleRun{})
	f.settings["/ip/smb"], f.menus["/ip/smb"] = true, []MikrotikItem{{}}
	f.empties = interfaceWords
	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: testAccProviderFactories,
		Steps:                    interfaceWordSteps(),
	})
}
