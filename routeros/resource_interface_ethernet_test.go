package routeros

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceEthernetAddress = "routeros_interface_ethernet.test"
const testInterfaceEthernetImportAddress = "routeros_interface_ethernet.importtest"

func TestAccInterfaceEthernetTest_basic(t *testing.T) {

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			// The last step puts ether2 back only when the first passed.
			testRestoreItem(t, "/interface/ethernet", []string{"default-name=ether2"},
				"name", "mtu", "arp", "speed", "auto-negotiation", "tx-flow-control", "rx-flow-control",
				"mdix-enable", "sfp-shutdown-temperature")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceEthernetConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceEthernetAddress),
							resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "name", "terraform"),
							// A real router caps the MTU at the port's l2mtu (1568 on a
							// hAP ax3), so the test stays below it.
							resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "mtu", "1400"),
							testCheckRouterItemAttr(testInterfaceEthernetAddress, "/interface/ethernet", "mtu", "1400"),
							// auto_negotiation = true + advertise || auto_negotiation = false + speed
							// resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "advertise", "10000M-full"),
							resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "arp", "disabled"),
							resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "auto_negotiation", "false"),
							resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "tx_flow_control", "auto"),
							resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "rx_flow_control", "auto"),
							resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "speed", "10G-baseT"),
							testCheckRouterItemAttr(testInterfaceEthernetAddress, "/interface/ethernet", "speed", "10G-baseT"),
							// A port of a real router has no field for MDI-X or an SFP it
							// does not have, and ether2 has no cable.
							testOnCHR(resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "mdix_enable", "false")),
							testOnCHR(resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "sfp_shutdown_temperature", "60")),

							// read only properties. #slave and #switch are not returned from the virtual switch
							// so we can add assertions.
							testOnCHR(resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "running", "true")),
						),
					},
					{
						// Destroy only forgets the port, so put ether2 back as
						// other tests (routing_bfd_configuration) expect it.
						Config: testAccInterfaceEthernetRestoreConfig(),
						Check:  resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "name", "ether2"),
					},
				},
			})
		})
	}
}

func TestAccInterfaceEthernetTest_import(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:       testAccInterfaceEthernetImportConfig(),
						ResourceName: testInterfaceEthernetImportAddress,
						// By the factory name: the ID of ether3 is *3 on a CHR and
						// another one on a real router.
						ImportStateId: "default_name=ether3",
						ImportState:   true,
						ImportStateCheck: func(states []*terraform.InstanceState) error {
							if len(states) != 1 {
								return fmt.Errorf("more than 1 states received, only one interface expected")
							}
							state := states[0]
							if !strings.HasPrefix(state.ID, "*") {
								return fmt.Errorf("the state has id %q, want a RouterOS id", state.ID)
							}
							if got := state.Attributes["name"]; got != "ether3" {
								return fmt.Errorf("imported interface %q, want ether3", got)
							}
							return nil
						},
					},
				},
			})
		})
	}
}

func testAccInterfaceEthernetConfig() string {
	return providerConfig + `

resource "routeros_interface_ethernet" "test" {
  factory_name              = "ether2"
  name                      = "terraform"
  mtu                       = "1400"
//   advertise                 = "10000M-full"
  arp                       = "disabled"
  auto_negotiation          = false
  tx_flow_control           = "auto"
  rx_flow_control           = "auto"
//   full_duplex  	            = "true"
  mdix_enable               = false
  sfp_shutdown_temperature  = 60
  speed                     = "10G-baseT"
}
`
}

func testAccInterfaceEthernetRestoreConfig() string {
	return providerConfig + `

resource "routeros_interface_ethernet" "test" {
  factory_name     = "ether2"
  name             = "ether2"
  mtu              = "1500"
  arp              = "enabled"
  auto_negotiation = true
}
`
}

func testAccInterfaceEthernetImportConfig() string {
	return providerConfig + `

resource "routeros_interface_ethernet" "importtest" {
  factory_name              = "ether3"
  name                      = "ether3"
  speed                     = "1Gbps" 
}
`
}

// power_cycle_ping_address takes an IP or a MAC address (PoE-out, not on CHR).
func TestInterfaceEthernetPowerCyclePingAddressValidation(t *testing.T) {
	validate := ResourceInterfaceEthernet().Schema["power_cycle_ping_address"].ValidateFunc
	for _, v := range []string{"192.0.2.1", "2001:db8::1", "AA:BB:CC:DD:EE:FF", "aa:bb:cc:dd:ee:ff"} {
		if _, errs := validate(v, "power_cycle_ping_address"); len(errs) > 0 {
			t.Errorf("%q rejected: %v", v, errs)
		}
	}
	for _, v := range []string{"router.example", "AA:BB:CC:DD:EE", "AA-BB-CC-DD-EE-FF", "aabb.ccdd.eeff",
		"AA:BB:CC:DD:EE:FF:00:11:22"} {
		if _, errs := validate(v, "power_cycle_ping_address"); len(errs) == 0 {
			t.Errorf("%q accepted", v)
		}
	}
	// RouterOS reports a MAC address in upper case.
	suppress := ResourceInterfaceEthernet().Schema["power_cycle_ping_address"].DiffSuppressFunc
	if !suppress("power_cycle_ping_address", "AA:BB:CC:DD:EE:FF", "aa:bb:cc:dd:ee:ff", nil) {
		t.Error("a MAC address in lower case shows a diff")
	}
	if suppress("power_cycle_ping_address", "AA:BB:CC:DD:EE:FF", "AA:BB:CC:DD:EE:00", nil) {
		t.Error("a different MAC address shows no diff")
	}
}

// A read skips the tx-queue counters of the interface through a copy of the
// schema: the shared schema stays as it is, also when interfaces are read in
// parallel (run with -race).
func TestInterfaceEthernetSkipsTxQueueCountersInACopy(t *testing.T) {
	s := ResourceInterfaceEthernet().Schema
	before := s[MetaSkipFields].Default.(string)
	item := MikrotikItem{"name": "ether1", "tx-queue0-packet": "1", "tx-queue1-packet": "2"}

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := updateSchemaWithRouterCapabilities(s, item)
			skip := loadSkipFields(c[MetaSkipFields].Default.(string))
			for _, f := range []string{"tx_queue0_packet", "tx_queue1_packet", "factory_name"} {
				if _, ok := skip[f]; !ok {
					t.Errorf("%s is not skipped", f)
				}
			}
		}()
	}
	wg.Wait()

	if got := s[MetaSkipFields].Default.(string); got != before {
		t.Fatalf("shared skip list changed:\n%s\nwant\n%s", got, before)
	}
	// Without tx-queue counters the schema is used as it is.
	if c := updateSchemaWithRouterCapabilities(s, MikrotikItem{"name": "ether1"}); c[MetaSkipFields] != s[MetaSkipFields] {
		t.Fatal("schema copied for an item without tx-queue counters")
	}
}

// The router answers an update with the whole interface, tx-queue counters
// included (CHR has none): the update reads that answer with the counters
// skipped too. Runs Terraform against a provider with a fake client.
func TestInterfaceEthernetUpdateSkipsTxQueueCounters(t *testing.T) {
	// The test sets the global RouterOSVersion, which acceptance tests
	// running at the same time read.
	if os.Getenv("TF_ACC") != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = "7.25.3"
	t.Setenv("ROS_STRICT_SCHEMA", "1") // an unknown field is an error

	c := &ethernetTestClient{item: MikrotikItem{
		".id": "*1", "name": "ether1", "default-name": "ether1", "comment": "",
		"tx-queue0-packet": "5", "tx-queue1-packet": "7",
	}}
	p := Provider()
	p.ConfigureContextFunc = func(context.Context, *schema.ResourceData) (interface{}, diag.Diagnostics) {
		return c, nil
	}
	config := func(comment string) string {
		return `
provider "routeros" {
  hosturl  = "https://127.0.0.1:1"
  username = "admin"
}

resource "routeros_interface_ethernet" "test" {
  factory_name = "ether1"
  name         = "ether1"
  comment      = "` + comment + `"
}
`
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: protoFactories{
			"routeros": func() (tfprotov5.ProviderServer, error) { return providerServer(p), nil },
		},
		Steps: []resource.TestStep{
			{
				Config: config("uplink"),
				Check:  resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "comment", "uplink"),
			},
			{
				Config: config("trunk"),
				Check:  resource.TestCheckResourceAttr(testInterfaceEthernetAddress, "comment", "trunk"),
			},
		},
	})
}

// ethernetTestClient holds one ethernet interface; an update changes it and
// answers with the whole item, as RouterOS does.
type ethernetTestClient struct {
	mu   sync.Mutex
	item MikrotikItem
}

func (c *ethernetTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *ethernetTestClient) GetTransport() TransportType  { return TransportREST }
func (c *ethernetTestClient) SendRequest(method crudMethod, _ *URL, item MikrotikItem, result interface{}) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch method {
	case crudRead:
		*result.(*[]MikrotikItem) = []MikrotikItem{c.copy()}
	case crudUpdate:
		for k, v := range item {
			if !strings.HasPrefix(k, "!") {
				c.item[k] = v
			}
		}
		*result.(*MikrotikItem) = c.copy()
	}
	return nil
}

func (c *ethernetTestClient) copy() MikrotikItem {
	res := MikrotikItem{}
	for k, v := range c.item {
		res[k] = v
	}
	return res
}
