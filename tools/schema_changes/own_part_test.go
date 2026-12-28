package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The command writes the own part of a resource that was written by hand, and
// what the generator makes of it has the same schema. One of each kind; all of
// them take a minute: make own-part RESOURCE=all.
func TestOwnPartOfExisting(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles the provider")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	f := testFacts(t)
	src, err := loadSources(filepath.Join(root, "routeros"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		// The rule of a firewall: a function around the resource, and an order.
		"routeros_ip_firewall_raw": {"ordered: true", "to: firewallRule(_)", "set: MetaSetUnsetFields", "habits: [required]"},
		// Blocks.
		"routeros_routing_bgp_template": {"  output:\n    type: list", "  output.redistribute:\n"},
		"routeros_capsman_interface":    {"    type: map\n", "  mtu: TODO why the resource does not have it"},
		// Secrets, a default, states of older versions.
		"routeros_snmp_community": {"to: upgradeStringsToLists(_, \"denied_oids\")", "    default: MD5\n", "resourceSNMPCommunityStateUpgraders()",
			"func resourceSNMPCommunityStateUpgraders() []schema.StateUpgrader {"},
		// Settings, with a name of its own and functions of its own.
		"routeros_tool_romon": {"rename:\n  romon_id: id\n", "keep: [romon_id, secrets]", "set: ReadContext, to: 'readAnew("},
		// CustomizeDiff, written inside the function of the resource.
		"routeros_system_certificate_settings": {"set: CustomizeDiff, to: resourceSystemCertificateSettingsCustomizeDiff()",
			"func resourceSystemCertificateSettingsCustomizeDiff() schema.CustomizeDiffFunc {"},
		// A name that the provider translates.
		"routeros_ip_dhcp_server": {"rename:\n  src_address: server-address\n"},
		// Validations that take more, or less, than the dump has.
		"routeros_system_keymat_provider": {"to: 'validation.All(validation.IntAtLeast(8), "},
		"routeros_interface_l2tp_client":  {`"l2tpv2", "l2tpv3-ip", "l2tpv3-udp", "l2tpv"`},
		"routeros_ip_route":               {"set: ValidateFunc, to: validation.IsCIDR"},
		// The ID of settings comes from the path, whatever MetaId says.
		"routeros_ip_tftp_settings": {"set: MetaId, to: PropId(Name), why: Kept as the default in the schema. The ID in the state comes from the path of the menu."},
		// That of an item does not.
		"routeros_ip_firewall_service_port": {"set: MetaId, to: PropId(Name), why: 'The ID in the state is the name, not the number that RouterOS gives the item.'"},
		// The router makes the items.
		"routeros_ip_hotspot_service_port": {"adopted:\n  by: name\n", "habits: [no_description, read_only]"},
	}
	var names []string
	for name := range want {
		names = append(names, name)
	}
	slices.Sort(names)
	all, err := f.ownPartsOf(root, src, "known.txt", strings.Join(names, ","))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		if len(m.stops) > 0 || len(m.left) > 0 {
			t.Errorf("%s is not proven: %v %v", m.name, m.stops, m.left)
		}
		text, err := m.text()
		if err != nil {
			t.Fatal(err)
		}
		functions, err := m.ownFile()
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want[m.name] {
			if !strings.Contains(text+functions, w) {
				t.Errorf("%s: no %q in\n%s%s", m.name, w, text, functions)
			}
		}
		// It does not pass before a person has read it.
		if strings.Contains(text, "TODO") {
			if _, err := readOwnPart(m.name, []byte(text)); err == nil || !strings.Contains(err.Error(), "gap") {
				t.Errorf("%s: a TODO passes: %v", m.name, err)
			}
		}
	}
}

// What the command cannot do has a reason, and never a part that looks finished.
func TestOwnPartStops(t *testing.T) {
	f := testFacts(t)
	src, err := loadSources("../../routeros")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"routeros_interface_w60g": "no dump has the menu",
		"routeros_wireguard_keys": "the schema is not in resSchema",
	} {
		all, err := f.ownPartsOf("../..", src, "known.txt", name)
		if err != nil {
			t.Fatal(err)
		}
		text, err := all[0].text()
		if err != nil || !strings.Contains(text, "not finished") || !strings.Contains(text, want) {
			t.Errorf("%s: want %q, got %v\n%s", name, want, err, text)
		}
	}
	if _, err := f.ownPartsOf("../..", src, "known.txt", "routeros_nothing"); err == nil {
		t.Error("a resource that nobody has passes")
	}
}
