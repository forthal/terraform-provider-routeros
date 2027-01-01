package routeros

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// What is sensitive, and what is not:
//
//   - A value that is a secret by itself: a password, a key, a cookie of L2TPv3, the community of SNMP. Also a text that
//     often has one inside: the contents of a file, a certificate in PEM format (the key may be in the same text), the
//     environment of a container, RADIUS attributes, the answer of routeros_api_command.
//   - Not a text people write themselves and need the changes of in a plan, although they can put a secret into it:
//     scripts (source, on_event, the ones of netwatch, PPP, DHCP and VRRP), cmd, entrypoint and healthcheck_cmd of a
//     container, the value of a DHCP option, and URLs. The page of the provider says so (templates/index.md.tmpl), and to
//     pass a secret as a sensitive variable. Terraform does not know that a computed attribute repeats the text, so
//     that one is always sensitive (copiedText).

// reSecretAttribute matches the names that sound like a secret. It takes more than the log hides (reSecretField), so
// that a new attribute has to be looked at: mark it as Sensitive or, if it is no secret, add it to notSecret.
var reSecretAttribute = regexp.MustCompile(`(^|_)(password|passphrase|passwd|secrets?|psk|ppk|pin|otp|[a-z0-9]*keys?|` +
	`tokens?|credentials?|cookies?|signature|private|identity|contents|file_content|pem|qr|raw_value)(_|$)`)

// secretDespiteName are secrets whose name does not tell.
var secretDespiteName = map[string]bool{
	"data routeros_x509.data": true, // the text may also hold the private key
}

// copiedText are the computed attributes that repeat a text Terraform shows, with the attribute that has the text.
var copiedText = map[string]string{
	"resource routeros_dhcp_client_option.raw_value":      "value",
	"resource routeros_ip_dhcp_client_option.raw_value":   "value",
	"resource routeros_ip_dhcp_server_option.raw_value":   "value",
	"resource routeros_ipv6_dhcp_client_option.raw_value": "value",
	"resource routeros_ipv6_dhcp_relay_option.raw_value":  "value",
	"resource routeros_ipv6_dhcp_server_option.raw_value": "value",
	"resource routeros_system_certificate.scep_url":       "sign_via_scep.scep_url",
}

// mayHoldSecret tells whether an attribute has to be sensitive or listed in notSecret, by its name, such as
// files.contents, and by the field of RouterOS, whose value the log may hide. menu is the one of the resource. In a
// data source the attribute is in a list of the provider's own, so the last part alone may be the field, too.
func mayHoldSecret(menu, name, field string) bool {
	last := name[strings.LastIndex(name, ".")+1:]
	return reSecretAttribute.MatchString(last) || secretField(menu, field) || secretField(menu, SnakeToKebab(last))
}

func TestMayHoldSecret(t *testing.T) {
	for _, c := range []struct {
		menu, name, field string
		want              bool
	}{
		{"/x", "new_password", "new-password", true},
		{"/x", "list.otp_seed", "list.otp-seed", true},
		{"/x", "raw_value", "raw-value", true},
		{"/x", "send_cookie", "send-cookie", true},
		{"/x", "monkey_name", "monkey-name", true}, // rather one too many
		{"/x", "passive", "passive", false},
		{"/x", "tcp_syncookies", "tcp-syncookies", false},
		{"/snmp/community", "name", "name", true},
		{"/x", "name", "name", false},
		{"/zerotier", "instance", "identity", true},           // renamed by the provider
		{"/container/envs", "envs.value", "envs.value", true}, // only the last part is the field
		{"/container/envs", "envs.name", "envs.name", false},
	} {
		if got := mayHoldSecret(c.menu, c.name, c.field); got != c.want {
			t.Errorf("%s of %s: %v, want %v", c.name, c.menu, got, c.want)
		}
	}
}

// notSecret are the attributes with such a name, and the maps, that Terraform may show, by the reason.
var notSecret = map[string][]string{
	"the name of an authority, which every request has": {
		"resource routeros_certificate_scep_server_ra.ca_identity",
	},
	"a public key, or its fingerprint": {
		"resource routeros_interface_wireguard.public_key",
		"resource routeros_interface_wireguard_peer.public_key",
		"resource routeros_ip_ssh_known_hosts.key",
		"resource routeros_ip_ssh_server.host_key_fingerprint",
		"resource routeros_wireguard.public_key",
		"resource routeros_wireguard_peer.public_key",
	},
	"a certificate, which is public, without the rest of the text it came from": {
		"data routeros_x509.pem",
	},
	"the items of /ppp/secret, without their passwords": {
		"data routeros_ppp_secrets.secrets",
	},
	"the name or the number of a key, a file or a group on the router": {
		"resource routeros_container_envs.key", // the name of the variable
		"resource routeros_ip_ipsec_identity.key",
		"resource routeros_ip_ipsec_identity.remote_key",
		"resource routeros_ip_ipsec_key_psk.key_id",
		"resource routeros_system_certificate.import.key_file_name",
		"resource routeros_system_certificate.smart_card_key",
		"resource routeros_system_ntp_client_servers.auth_key",
		"resource routeros_routing_rip_interface_template.key_chain",
		"resource routeros_routing_rip_keys.key_id",
		"resource routeros_system_ntp_key.key_id",
		"resource routeros_system_ntp_server.auth_key",
		"resource routeros_wifi_access_list.multi_passphrase_group",
		"resource routeros_wifi_network.aaa_password_format",
		"resource routeros_wifi_network.security_eap_anonymous_identity",
		"resource routeros_wifi_network.security_ft_r0_key_lifetime",
		"resource routeros_wifi_network.security_group_key_update",
		"resource routeros_wifi_network.security_multi_passphrase_group",
		"resource routeros_wifi_security.multi_passphrase_group",
		"resource routeros_interface_wireless_security_profiles.static_transmit_key",
	},
	"the owner, type, size, use or algorithm of a key or a signature": {
		"data routeros_x509.key_type",
		"data routeros_x509.signature_algorithm",
		"resource routeros_interface_wireless_access_list.private_algo",
		"resource routeros_interface_wireless_security_profiles.static_sta_private_algo",
		"resource routeros_ip_ipsec_key.key_size",
		"resource routeros_ip_ssh_known_hosts.key_type",
		"resource routeros_ip_ssh_server.host_key_size",
		"resource routeros_ip_ssh_server.host_key_type",
		"resource routeros_system_certificate.key_size",
		"resource routeros_system_certificate.key_type",
		"resource routeros_system_certificate.key_usage",
		"resource routeros_system_keymat_provider.key_size",
		"resource routeros_system_user_sshkeys.key_owner",
		"resource routeros_system_user_sshkeys.key_type",
	},
	"a time": {
		"resource routeros_ip_hotspot_profile.http_cookie_lifetime",
		"resource routeros_ip_hotspot_user_profile.mac_cookie_timeout",
		"resource routeros_capsman_security.group_key_update",
		"resource routeros_interface_wireless_security_profiles.group_key_update",
		"resource routeros_wifi_security.ft_r0_key_lifetime",
		"resource routeros_wifi_security.group_key_update",
	},
	"a yes or no": {
		"resource routeros_ip_hotspot_user_profile.add_mac_cookie",
		"resource routeros_interface_wireless.allow_sharedkey",
		"resource routeros_ip_ssh_server.always_allow_password_login",
		"resource routeros_routing_bgp_connection.output.remove_private_as",
		"resource routeros_routing_bgp_template.output.remove_private_as",
		"resource routeros_system_certificate.private_key", // whether the certificate has one
		"resource routeros_zerotier_controller.private",
	},
	"a setting that takes keywords or a number": {
		"resource routeros_interface_bonding.lacp_user_key",
		"resource routeros_interface_l2tp_client.l2tpv3_cookie_length",
		"resource routeros_interface_l2tp_ether.cookie_length",
		"resource routeros_interface_l2tp_server.l2tpv3_cookie_length",
		"resource routeros_ip_dhcp_server_config.radius_password", // `empty` or `same-as-user`
		"resource routeros_ip_ipsec_profile.ppk",
		"resource routeros_ip_ipsec_settings.ddos_cookie_threshold",
		"resource routeros_ip_ssh_server.password_authentication",
		"resource routeros_ip_ssh_server.publickey_authentication_options",
		"resource routeros_system_user_settings.minimum_password_length",
		"resource routeros_wifi_aaa.password_format",
	},
	"a name of a user, a router or an authority, or a pattern for it": {
		"data routeros_wifi_easy_connect.eap_identity",
		"resource routeros_capsman_provisioning.identity_regexp",
		"resource routeros_interface_dot1x_client.anon_identity",
		"resource routeros_interface_dot1x_client.identity",
		"resource routeros_system_certificate.sign_via_scep.ca_identity",
		"resource routeros_user_manager_advanced.web_private_username",
		"resource routeros_wifi_cap.current_caps_man_identity",
		"resource routeros_wifi_provisioning.identity_regexp",
		"resource routeros_wifi_security.eap_anonymous_identity",
		"resource routeros_zerotier.identity_public",
	},
	"a map of settings of a menu without secrets": {
		"resource routeros_capsman_configuration.channel",
		"resource routeros_capsman_configuration.datapath",
		"resource routeros_capsman_configuration.rates",
		"resource routeros_capsman_interface.channel",
		"resource routeros_capsman_interface.configuration",
		"resource routeros_capsman_interface.datapath",
		"resource routeros_capsman_interface.rates",
		"resource routeros_wifi.aaa",
		"resource routeros_wifi.channel",
		"resource routeros_wifi.configuration",
		"resource routeros_wifi.datapath",
		"resource routeros_wifi.interworking",
		"resource routeros_wifi.steering",
		"resource routeros_wifi_configuration.aaa",
		"resource routeros_wifi_configuration.channel",
		"resource routeros_wifi_configuration.datapath",
		"resource routeros_wifi_configuration.interworking",
		"resource routeros_wifi_configuration.steering",
	},
}

// No plan shows a secret. An attribute the log hides, one whose name sounds like a secret and a map, which takes any
// setting, is sensitive or listed in notSecret with the reason.
//
// The schema is the one Terraform gets: it has no Sensitive for an attribute in a computed list of objects, so there
// the list has to have it.
func TestSecretsAreSensitive(t *testing.T) {
	staticTestSetVersion(t)
	provider := Provider()
	reasons := map[string]string{}
	for reason, attributes := range notSecret {
		for _, a := range attributes {
			if reasons[a] != "" {
				t.Errorf("notSecret has %s twice", a)
			}
			reasons[a] = reason
		}
	}
	used, sensitive, shown := map[string]bool{}, 0, map[string]bool{}

	check := func(of string, r *schema.Resource, block *tfprotov5.SchemaBlock) {
		menu, field := "", func(s string) string { return SnakeToKebab(s) }
		if r != nil && r.Schema[MetaResourcePath] != nil {
			menu, field = r.Schema[MetaResourcePath].Default.(string), routerOSField(r)
		}
		forEachAttribute(block, func(name string, ty tftypes.Type, hidden bool) {
			last := name[strings.LastIndex(name, ".")+1:]
			isMap := ty.Is(tftypes.Map{})
			if strings.HasPrefix(last, "___") || isMap && last == KeyFilter {
				return // of the provider itself, and what a data source looks for
			}
			key := of + "." + name
			shown[key] = !hidden
			if !isMap && !secretDespiteName[key] && copiedText[key] == "" && !mayHoldSecret(menu, name, field(name)) {
				return
			}
			switch {
			case hidden && reasons[key] != "":
				t.Errorf("%s is sensitive, and notSecret has it as %s", key, reasons[key])
			case hidden:
				sensitive++
			case reasons[key] == "":
				t.Errorf("%s may hold a secret and a plan shows it: mark it as Sensitive, or the computed list it is in; "+
					"if it is no secret, add it to notSecret", key)
			}
			used[key] = true
		})
	}

	res, err := schema.NewGRPCProviderServer(provider).GetProviderSchema(context.Background(), &tfprotov5.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	check("provider", nil, res.Provider.Block)
	for name, s := range res.ResourceSchemas {
		check("resource "+name, provider.ResourcesMap[name], s.Block)
	}
	for name, s := range res.DataSourceSchemas {
		check("data "+name, provider.DataSourcesMap[name], s.Block)
	}
	for a := range reasons {
		if !used[a] {
			t.Errorf("notSecret has %s, which does not exist or does not need it", a)
		}
	}
	for a := range secretDespiteName {
		if !used[a] {
			t.Errorf("secretDespiteName has %s, which does not exist", a)
		}
	}
	for a, text := range copiedText {
		if source := a[:strings.Index(a, ".")+1] + text; !used[a] || !shown[source] {
			t.Errorf("copiedText has %s, but it does not exist, or Terraform does not show %s", a, source)
		}
	}
	if sensitive < 90 {
		t.Errorf("only %d sensitive attributes found", sensitive)
	}
}

// forEachAttribute calls f for every attribute of a schema, also for the ones of the objects in a list. hidden tells
// whether Terraform hides the value.
func forEachAttribute(block *tfprotov5.SchemaBlock, f func(name string, ty tftypes.Type, hidden bool)) {
	var inType func(name string, ty tftypes.Type, hidden bool)
	inType = func(name string, ty tftypes.Type, hidden bool) {
		switch ty := ty.(type) {
		case tftypes.List:
			inType(name, ty.ElementType, hidden)
		case tftypes.Set:
			inType(name, ty.ElementType, hidden)
		case tftypes.Map:
			f(name, ty, hidden)
		case tftypes.Object:
			for n, t := range ty.AttributeTypes {
				if !t.Is(tftypes.Map{}) {
					f(name+"."+n, t, hidden)
				}
				inType(name+"."+n, t, hidden)
			}
		}
	}
	var walk func(prefix string, block *tfprotov5.SchemaBlock)
	walk = func(prefix string, block *tfprotov5.SchemaBlock) {
		for _, a := range block.Attributes {
			if !a.Type.Is(tftypes.Map{}) {
				f(prefix+a.Name, a.Type, a.Sensitive)
			}
			inType(prefix+a.Name, a.Type, a.Sensitive)
		}
		for _, b := range block.BlockTypes {
			walk(prefix+b.TypeName+".", b.Block)
		}
	}
	walk("", block)
}

// reShownText matches the texts a plan shows although people can put a secret into them, as the page of the provider
// lists them (templates/index.md.tmpl).
var reShownText = regexp.MustCompile(`[._](script|source|url|cmd|entrypoint|http_path|doh_servers?)$|` +
	`\.on_(event|login|logout|up|down|master|backup|fail)$|dhcp_(server|client)_option\.value$`)

// Terraform hides a sensitive value in a plan, but not in the message of a validation. The value of a text it shows
// can come from a sensitive variable.
func TestValidationsHaveNoSecret(t *testing.T) {
	const secret = "S3cret"
	values := []string{secret, secret + ",b", " " + secret, secret + " ", "-" + secret, strings.Repeat(secret, 100),
		strings.Repeat(secret, 1000), "https://" + secret, "http:" + secret, "http://%zz" + secret, "http://" + secret + "/\x7f"}
	count := 0
	check := func(name string, s *schema.Schema, v interface{}) {
		var got []string
		if s.ValidateFunc != nil {
			count++
			warnings, errs := s.ValidateFunc(v, "attribute")
			got = append(warnings, fmt.Sprint(errs))
		}
		if s.ValidateDiagFunc != nil {
			count++
			got = append(got, fmt.Sprint(s.ValidateDiagFunc(v, cty.GetAttrPath("attribute"))))
		}
		if m := strings.Join(got, " "); strings.Contains(m, secret) {
			t.Errorf("%s: the message for %q has the secret: %s", name, v, m)
		}
	}
	var walk func(name string, attributes map[string]*schema.Schema)
	walk = func(name string, attributes map[string]*schema.Schema) {
		for n, s := range attributes {
			if block, ok := s.Elem.(*schema.Resource); ok {
				walk(name+"."+n, block.Schema)
			}
			// The source of a multicast stream is an address, and no script.
			if !s.Sensitive && (!reShownText.MatchString(name+"."+n) || n == "source" && name == "resource routeros_routing_igmp_proxy_mfc") {
				continue
			}
			for _, v := range values {
				switch s.Type {
				case schema.TypeString:
					check(name+"."+n, s, v)
				case schema.TypeMap:
					check(name+"."+n, s, map[string]interface{}{"passphrase": v})
					check(name+"."+n, s, map[string]interface{}{"wrong-key": v})
				}
				if elem, ok := s.Elem.(*schema.Schema); ok && elem.Type == schema.TypeString {
					check(name+"."+n, elem, v)
				}
			}
		}
	}
	p := Provider()
	walk("provider", p.Schema)
	for name, r := range p.ResourcesMap {
		walk("resource "+name, r.Schema)
	}
	for name, r := range p.DataSourcesMap {
		walk("data "+name, r.Schema)
	}
	if count == 0 {
		t.Error("no validation of a sensitive attribute found")
	}
}

func TestValidationSecretLen(t *testing.T) {
	for v, want := range map[string]bool{"1234567": false, "12345678": true, strings.Repeat("a", 63): true, strings.Repeat("a", 64): false} {
		if _, errs := ValidationSecretLen(8, 63)(v, "passphrase"); (len(errs) == 0) != want {
			t.Errorf("%q: %v", v, errs)
		}
	}
}

func TestValidationHttpUrl(t *testing.T) {
	for v, want := range map[string]bool{
		"http://scep.example.com/scep/test": true, "HTTP://192.0.2.1:8080/x?y=z": true, "https://scep.example.com/": false,
		"scep.example.com/scep": false, "http:///scep": false, "http://%zz/": false, "": false,
	} {
		if _, errs := ValidationHttpUrl(v, "scep_url"); (len(errs) == 0) != want {
			t.Errorf("%q: %v", v, errs)
		}
		if _, errs := validation.IsURLWithScheme([]string{"http"})(v, "scep_url"); (len(errs) == 0) != want {
			t.Errorf("%q: IsURLWithScheme disagrees: %v", v, errs)
		}
	}
}
