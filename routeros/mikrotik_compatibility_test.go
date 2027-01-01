package routeros

import (
	"maps"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestCompatWriteFields(t *testing.T) {
	tests := []struct {
		name string
		path string
		in   MikrotikItem
		want MikrotikItem
	}{
		{"ssh", "/ip/ssh",
			MikrotikItem{"allow-none-crypto": "yes", "always-allow-password-login": "yes"},
			MikrotikItem{"password-authentication": "yes"}},
		{"ssh password login off", "/ip/ssh",
			MikrotikItem{"always-allow-password-login": "no", "strong-crypto": "yes"},
			MikrotikItem{"password-authentication": "yes-if-no-key", "strong-crypto": "yes"}},
		{"ssh password-authentication from state", "/ip/ssh",
			MikrotikItem{"always-allow-password-login": "no", "password-authentication": "yes"},
			MikrotikItem{"password-authentication": "yes-if-no-key"}},
		{"bridge priority decimal", "/interface/bridge/port",
			MikrotikItem{"priority": "80"},
			MikrotikItem{"priority": "0x50"}},
		{"bridge priority hex", "/interface/bridge/port",
			MikrotikItem{"priority": "0x80"},
			MikrotikItem{"priority": "0x80"}},
		{"logging bsd-syslog", "/system/logging/action",
			MikrotikItem{"bsd-syslog": "no", "name": "a"},
			MikrotikItem{"name": "a"}},
		{"bgp removed parameters", "/routing/bgp/template",
			MikrotikItem{"input.accept-unknown": "", "cluster-id": "0.0.0.0", "router-id": "1.1.1.1",
				"input.ignore-as-path-len": "yes", "name": "t"},
			MikrotikItem{"name": "t"}},
		{"bgp empty attr-error-handling", "/routing/bgp/connection",
			MikrotikItem{"input.attr-error-handling": "", "name": "c"},
			MikrotikItem{"input.attr-error-handling": "default", "name": "c"}},
		{"bgp attr-error-handling", "/routing/bgp/template",
			MikrotikItem{"input.attr-error-handling": "revised", "name": "t"},
			MikrotikItem{"input.attr-error-handling": "revised", "name": "t"}},
		{"bgp add-path-out not configured", "/routing/bgp/connection",
			MikrotikItem{"add-path-out": "none", "name": "c"},
			MikrotikItem{"name": "c"}},
		{"bgp output.add-path without add_path_out", "/routing/bgp/connection",
			MikrotikItem{"output.add-path": "ipv6", "name": "c"},
			MikrotikItem{"output.add-path": "ipv6", "name": "c"}},
		{"user group, old fields", "/user-manager/user/group",
			MikrotikItem{"inner-auths": "ttls-pap", "outer-auths": ""},
			MikrotikItem{"inner-auths": "ttls-pap", "outer-auths": ""}},
		{"user group, old fields next to allowed-auth-methods", "/user-manager/user/group",
			MikrotikItem{"allowed-auth-methods": "pap", "inner-auths": "", "outer-auths": "chap"},
			MikrotikItem{"allowed-auth-methods": "pap"}},
		{"user group, old fields next to offered-eap-methods", "/user-manager/user/group",
			MikrotikItem{"offered-eap-methods": "tls", "inner-auths": "", "outer-auths": "chap"},
			MikrotikItem{"offered-eap-methods": "tls"}},
		{"user group, method without an old form", "/user-manager/user/group",
			MikrotikItem{"inner-auths": "ttls-pap", "outer-auths": "pap,tls (only in offered_eap_methods)"},
			MikrotikItem{"inner-auths": "ttls-pap"}},
		{"ovpn server", "/interface/ovpn-server/server",
			MikrotikItem{"enabled": "no", "name": "s"},
			MikrotikItem{"disabled": "yes", "name": "s"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := maps.Clone(tt.in)
			compatWriteFields(got, tt.path, nil)
			if !maps.Equal(got, tt.want) {
				t.Errorf("compatWriteFields() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompatUnsetFields(t *testing.T) {
	for _, path := range []string{"/routing/bgp/connection", "/routing/bgp/template"} {
		got := MikrotikItem{"!input.attr-error-handling": "", "!input.filter": "", "name": "c"}
		compatUnsetFields(got, path)
		want := MikrotikItem{"input.attr-error-handling": "default", "!input.filter": "", "name": "c"}
		if !maps.Equal(got, want) {
			t.Errorf("compatUnsetFields(%s) = %v, want %v", path, got, want)
		}
	}
	got := MikrotikItem{"!input.attr-error-handling": ""}
	if compatUnsetFields(got, "/routing/bgp/vpn"); !maps.Equal(got, MikrotikItem{"!input.attr-error-handling": ""}) {
		t.Errorf("compatUnsetFields(/routing/bgp/vpn) = %v", got)
	}
}

func TestCompatReadFields(t *testing.T) {
	tests := []struct {
		name string
		path string
		in   MikrotikItem
		want MikrotikItem
	}{
		{"ssh yes", "/ip/ssh",
			MikrotikItem{"password-authentication": "yes"},
			MikrotikItem{"password-authentication": "yes", "always-allow-password-login": "yes"}},
		{"ssh yes-if-no-key", "/ip/ssh",
			MikrotikItem{"password-authentication": "yes-if-no-key"},
			MikrotikItem{"password-authentication": "yes-if-no-key", "always-allow-password-login": "no"}},
		{"ssh no", "/ip/ssh",
			MikrotikItem{"password-authentication": "no"},
			MikrotikItem{"password-authentication": "no", "always-allow-password-login": "no"}},
		{"bgp add-path all", "/routing/bgp/connection",
			MikrotikItem{"output.add-path": "ip,ipv6", "name": "c"},
			MikrotikItem{"output.add-path": "ip,ipv6", "add-path-out": "all", "name": "c"}},
		{"bgp add-path empty", "/routing/bgp/template",
			MikrotikItem{"output.add-path": "", "name": "t"},
			MikrotikItem{"output.add-path": "", "add-path-out": "none", "name": "t"}},
		{"bgp no add-path", "/routing/bgp/connection",
			MikrotikItem{".id": "*1", "name": "c"},
			MikrotikItem{".id": "*1", "add-path-out": "none", "name": "c"}},
		{"bgp empty reply to a set over the API", "/routing/bgp/connection",
			MikrotikItem{},
			MikrotikItem{}},
		{"bgp add-path-out before 7.22", "/routing/bgp/connection",
			MikrotikItem{"add-path-out": "all", "name": "c"},
			MikrotikItem{"add-path-out": "all", "name": "c"}},
		{"ovpn server", "/interface/ovpn-server/server",
			MikrotikItem{"disabled": "true", "name": "s"},
			MikrotikItem{"enabled": "no", "name": "s"}},
		{"dhcp matcher of all servers", "/ip/dhcp-server/matcher",
			MikrotikItem{".id": "*1", "name": "m"},
			MikrotikItem{".id": "*1", "name": "m", "server": "all"}},
		{"dhcp matcher of one server", "/ip/dhcp-server/matcher",
			MikrotikItem{".id": "*1", "name": "m", "server": "dhcp1"},
			MikrotikItem{".id": "*1", "name": "m", "server": "dhcp1"}},
		{"dhcp matcher, empty reply to a set over the API", "/ip/dhcp-server/matcher",
			MikrotikItem{},
			MikrotikItem{}},
		{"gre6 to any address", "/interface/gre6",
			MikrotikItem{".id": "*1", "remote-address": ""},
			MikrotikItem{".id": "*1", "remote-address": "::"}},
		{"gre6 to any address in a VRF", "/interface/gre6",
			MikrotikItem{".id": "*1", "remote-address": "@vrf1"},
			MikrotikItem{".id": "*1", "remote-address": "::@vrf1"}},
		{"ipipv6 to any address in a VRF", "/interface/ipipv6",
			MikrotikItem{".id": "*1", "remote-address": "@vrf1"},
			MikrotikItem{".id": "*1", "remote-address": "::@vrf1"}},
		{"gre6 to one address", "/interface/gre6",
			MikrotikItem{".id": "*1", "remote-address": "2001:db8::1"},
			MikrotikItem{".id": "*1", "remote-address": "2001:db8::1"}},
		{"user group before 7.26", "/user-manager/user/group",
			MikrotikItem{"inner-auths": "ttls-pap", "outer-auths": "pap"},
			MikrotikItem{"inner-auths": "ttls-pap", "outer-auths": "pap"}},
		{"user group", "/user-manager/user/group",
			MikrotikItem{"allowed-auth-methods": "pap,eap-tls,eap-ttls-pap", "offered-eap-methods": "tls,peap"},
			MikrotikItem{"allowed-auth-methods": "pap,eap-tls,eap-ttls-pap", "offered-eap-methods": "tls,peap",
				"inner-auths": "ttls-pap", "outer-auths": "pap,eap-tls,eap-peap"}},
		{"user group without an old form", "/user-manager/user/group",
			MikrotikItem{"allowed-auth-methods": "eap-tls,eap-new", "offered-eap-methods": "mschap2"},
			MikrotikItem{"allowed-auth-methods": "eap-tls,eap-new", "offered-eap-methods": "mschap2", "inner-auths": "",
				"outer-auths": "eap-tls (only in allowed_auth_methods),eap-new (only in allowed_auth_methods)," +
					"mschap2 (only in offered_eap_methods)"}},
		{"user group, empty reply to a set over the API", "/user-manager/user/group",
			MikrotikItem{},
			MikrotikItem{}},
		{"bonding, none without its name", "/interface/bonding",
			MikrotikItem{".id": "*1", "primary": "", "comment": ""},
			MikrotikItem{".id": "*1", "primary": "none", "comment": ""}},
		{"wifi configuration, auto without its name", "/interface/wifi/configuration",
			MikrotikItem{"security.owe-transition-interface": ""},
			MikrotikItem{"security.owe-transition-interface": "auto"}},
		{"bonding, an interface", "/interface/bonding",
			MikrotikItem{".id": "*1", "primary": "ether3"},
			MikrotikItem{".id": "*1", "primary": "ether3"}},
		{"bonding, no primary in the reply", "/interface/bonding",
			MikrotikItem{".id": "*1"},
			MikrotikItem{".id": "*1"}},
		{"gre6, empty reply to a set over the API", "/interface/gre6",
			MikrotikItem{},
			MikrotikItem{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := maps.Clone(tt.in)
			got := compatReadFields(in, tt.path, nil)
			if !maps.Equal(got, tt.want) {
				t.Errorf("compatReadFields() = %v, want %v", got, tt.want)
			}
			if !maps.Equal(in, tt.in) {
				t.Errorf("compatReadFields() changed its input: %v", in)
			}
		})
	}
}

// Each field with a word is one of the resource of its menu.
func TestInterfaceWords(t *testing.T) {
	attributes := map[string]map[string]*schema.Schema{}
	for _, r := range Provider().ResourcesMap {
		if path := r.Schema[MetaResourcePath]; path != nil {
			attributes[path.Default.(string)] = r.Schema
		}
	}
	for menu, fields := range interfaceWords {
		for field := range fields {
			name, _, _ := strings.Cut(KebabToSnake(field), ".")
			for attribute, f := range attributeFields(attributes[menu]) {
				if f == field { // an attribute of its own, not a part of a map
					name = attribute
				}
			}
			s := attributes[menu][name]
			if s != nil && s.Elem != nil { // a list or a map of texts
				s, _ = s.Elem.(*schema.Schema)
			}
			if s == nil || s.Type != schema.TypeString {
				t.Errorf("%s %s: no attribute for a word", menu, field)
			}
		}
	}
}

func TestOutputOnlyFromAddPathOut(t *testing.T) {
	res := ResourceRoutingBgpConnection()
	outputType := res.CoreConfigSchema().ImpliedType().AttributeType("output")
	outputBlock := cty.ListVal([]cty.Value{cty.NullVal(outputType.ElementType())})

	tests := []struct {
		name   string
		config map[string]cty.Value
		state  map[string]string
		want   bool
	}{
		{"add_path_out, no output block, block from output.add-path",
			map[string]cty.Value{"add_path_out": cty.StringVal("all")},
			map[string]string{"output.#": "1", "output.0.add_path.#": "2", "output.0.add_path.1": "ip", "output.0.add_path.2": "ipv6", "output.0.as_override": "false"},
			true},
		{"add_path_out, no output block, block with another field",
			map[string]cty.Value{"add_path_out": cty.StringVal("all")},
			map[string]string{"output.#": "1", "output.0.add_path.#": "2", "output.0.add_path.1": "ip", "output.0.add_path.2": "ipv6", "output.0.redistribute.#": "1", "output.0.redistribute.1": "connected"},
			false},
		{"no add_path_out",
			nil,
			map[string]string{"output.#": "1", "output.0.add_path.#": "2", "output.0.add_path.1": "ip", "output.0.add_path.2": "ipv6"},
			false},
		{"output block configured",
			map[string]cty.Value{"add_path_out": cty.StringVal("all"), "output": outputBlock},
			map[string]string{"output.#": "1", "output.0.add_path.#": "2", "output.0.add_path.1": "ip", "output.0.add_path.2": "ipv6"},
			false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attrs := map[string]string{"id": "*1", "name": "c"}
			maps.Copy(attrs, tt.state)
			d := res.Data(&terraform.InstanceState{ID: "*1", Attributes: attrs,
				RawConfig: rawConfigFor(res, tt.config)})
			if got := outputOnlyFromAddPathOut("output.#", "1", "0", d); got != tt.want {
				t.Errorf("outputOnlyFromAddPathOut() = %v, want %v", got, tt.want)
			}
		})
	}
}
