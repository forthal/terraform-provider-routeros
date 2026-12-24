package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// macAttributes are the attributes with a MAC address that do not compare it by
// themselves, as PropMacAddressRw and MacAddressEqual do. RouterOS takes a MAC
// address in several forms (02-00-00-00-01-0a, 2:0:0:0:1:a, see parseMac) and reads it
// back as 02:00:00:00:01:0A, so the plan would show a change that never goes
// away. TestMacAddressForms finds the ones that are missing here.
var macAttributes = map[string][]string{
	"/caps-man/access-list":  {"mac_address", "mac_address_mask"},
	"/caps-man/interface":    {"mac_address", "radio_mac"},
	"/caps-man/provisioning": {"radio_mac"},
	"/interface/bonding":     {"forced_mac_address"},
	"/interface/bridge":      {"admin_mac"},
	"/interface/bridge/filter": {"arp_dst_mac_address", "arp_src_mac_address", "dst_mac_address", "src_mac_address",
		"stp_root_address", "stp_sender_address"},
	"/interface/ethernet":              {"mac_address"},
	"/interface/ethernet/switch/rule":  {"dst_mac_address", "src_mac_address"},
	"/interface/lte/apn":               {"passthrough_mac"},
	"/interface/ovpn-server/server":    {"mac_address"},
	"/interface/veth":                  {"container_mac_address", "mac_address"},
	"/interface/wifi":                  {"mac_address"},
	"/interface/wifi/access-list":      {"mac_address", "mac_address_mask"},
	"/interface/wifi/interworking":     {"hessid"},
	"/interface/wifi/provisioning":     {"radio_mac"},
	"/interface/wireless":              {"station_bridge_clone_mac"},
	"/interface/wireless/connect-list": {"iw_hessid"},
	"/ip/firewall/filter":              {"src_mac_address"},
	"/ip/firewall/mangle":              {"src_mac_address"},
	"/ip/firewall/nat":                 {"src_mac_address"},
	"/ip/firewall/raw":                 {"src_mac_address"},
	"/ip/hotspot/ip-binding":           {"mac_address"},
	"/ipv6/firewall/filter":            {"src_mac_address"},
	"/ipv6/firewall/mangle":            {"src_mac_address"},
	"/ipv6/firewall/nat":               {"src_mac_address"},
}

// addMacForms has the attributes of macAttributes compare MAC addresses,
// besides what they suppress already.
func addMacForms(resources map[string]*schema.Resource) {
	for _, r := range resources {
		path, ok := r.Schema[MetaResourcePath]
		if !ok {
			continue
		}
		for _, name := range macAttributes[path.Default.(string)] {
			attr, ok := r.Schema[name]
			if !ok {
				continue // another resource of the same path
			}
			// A copy: some resources share the schema of an attribute.
			mac := *attr
			mac.DiffSuppressFunc = macEqual
			if attr.DiffSuppressFunc != nil {
				mac.DiffSuppressFunc = eitherEqual(attr.DiffSuppressFunc, macEqual)
			}
			r.Schema[name] = &mac
		}
	}
}
