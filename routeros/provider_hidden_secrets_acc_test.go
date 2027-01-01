package routeros

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	testHexKey = "0123456789abcdef"
	testKey256 = "YAnz5TF+lXXJte14tji3zlMNftft3yk4kO1xAhMkZ2c="

	// what the resources need (docs/index.md), without sensitive, and without
	// sniff and test, which only the sniffer needs
	testPolicyWithoutSensitive = "read,write,policy,api,rest-api"
)

// secretItem is an item with secrets. RouterOS hides those in hidden from a
// login without the policy sensitive, and shows those in shown, which the
// provider has as sensitive, too. What it does with those in either is not
// known: no test router of the maintainer has the menu, or it is new.
type secretItem struct {
	path                  string
	needs                 []unsettableNeed
	item                  MikrotikItem
	hidden, shown, either MikrotikItem
	since                 string // the first release with the secret; before, RouterOS refuses the item
}

// secretItems has the sensitive attributes of the provider that an item can be
// given. Measured on 7.25.3 (hAP ax3), without either; those with since on
// that release (CHR).
func secretItems() []secretItem {
	ospf := []unsettableNeed{
		{"/routing/ospf/instance", MikrotikItem{"name": "t047", "version": "2", "disabled": "yes"}},
		{"/routing/ospf/area", MikrotikItem{"name": "t047", "instance": "t047"}},
	}
	items := []secretItem{
		{path: "/app", item: MikrotikItem{"disabled": "yes"}, either: MikrotikItem{"environment": "web:T047=S3cret035",
			"yaml": "name: t047\nservices:\n  web:\n    image: 192.0.2.1/t047:1\n"}},
		{path: "/caps-man/access-list", item: MikrotikItem{}, either: MikrotikItem{"private-passphrase": "S3cret035"}},
		{path: "/caps-man/configuration", item: MikrotikItem{"name": "t047"}, either: MikrotikItem{"security.passphrase": "S3cret035"}},
		{path: "/caps-man/interface", item: MikrotikItem{"name": "t047", "disabled": "yes"},
			either: MikrotikItem{"security.passphrase": "S3cret035"}},
		{path: "/caps-man/security", item: MikrotikItem{"name": "t047"}, either: MikrotikItem{"passphrase": "S3cret035"}},
		{path: "/certificate/scep-server/ra", needs: []unsettableNeed{{"/certificate", MikrotikItem{"name": "t047", "common-name": "t047"}}},
			item:   MikrotikItem{"name": "t047", "server-url": "http://127.0.0.1:9/scep", "template": "t047", "disabled": "yes"},
			either: MikrotikItem{"challenge-password": "S3cret035"}},
		{path: "/container/envs", item: MikrotikItem{"list": "t047", "key": "A"}, shown: MikrotikItem{"value": "S3cret035"}},
		{path: "/disk", item: MikrotikItem{"type": "nvme-tcp", "nvme-tcp-address": "192.0.2.1", "disabled": "yes"},
			either: MikrotikItem{"nvme-tcp-password": "S3cret035"}},
		{path: "/disk", item: MikrotikItem{"type": "ramdisk", "ramdisk-size": "4194304", "nvme-tcp-export": "yes", "nvme-tcp-server-allow-host-name": "t047"},
			either: MikrotikItem{"nvme-tcp-server-password": "S3cret035"}},
		{path: "/disk", item: MikrotikItem{"type": "smb", "smb-address": "192.0.2.1", "disabled": "yes"},
			either: MikrotikItem{"smb-password": "S3cret035"}},
		{path: "/disk", item: MikrotikItem{"type": "sshfs", "sshfs-address": "192.0.2.1", "disabled": "yes"},
			either: MikrotikItem{"sshfs-password": "S3cret035"}},
		{path: "/disk", item: MikrotikItem{"type": "tmpfs", "tmpfs-max-size": "4194304", "smb-sharing": "yes", "smb-server-user": "t047"},
			either: MikrotikItem{"smb-server-password": "S3cret035"}},
		{path: "/file", item: MikrotikItem{"name": "t047.txt"}, shown: MikrotikItem{"contents": "S3cret035"}},
		{path: "/interface/dot1x/client", item: MikrotikItem{"interface": "ether4", "eap-methods": "eap-peap", "identity": "t",
			"disabled": "yes"}, hidden: MikrotikItem{"password": "S3cret035"}},
		{path: "/interface/l2tp-client", item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "use-ipsec": "yes",
			"disabled": "yes"}, hidden: MikrotikItem{"password": "S3cret035", "ipsec-secret": "S3cret036"}},
		{path: "/interface/l2tp-ether", item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "circuit-id": "t047",
			"use-ipsec": "yes", "disabled": "yes"}, hidden: MikrotikItem{"ipsec-secret": "S3cret035"}},
		{path: "/interface/l2tp-ether", item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "unmanaged-mode": "yes",
			"local-address": "192.0.2.2", "local-tunnel-id": "1", "remote-tunnel-id": "2", "local-session-id": "3",
			"remote-session-id": "4", "cookie-length": "8", "disabled": "yes"},
			shown: MikrotikItem{"send-cookie": testHexKey, "peer-cookie": testHexKey}},
		{path: "/interface/lte/apn", item: MikrotikItem{"name": "t047", "apn": "t", "authentication": "chap", "user": "u"},
			hidden: MikrotikItem{"password": "S3cret035"}},
		{path: "/file/sync", item: MikrotikItem{"local-path": "t047", "remote-path": "t047", "remote-address": "192.0.2.1", "mode": "upload", "disabled": "yes"},
			either: MikrotikItem{"password": "S3cret035"}},
		{path: "/interface/pptp-client", item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "t047", "disabled": "yes"},
			either: MikrotikItem{"password": "S3cret035"}},
		{path: "/interface/macsec", item: MikrotikItem{"name": "t047", "interface": "ether4", "disabled": "yes"},
			either: MikrotikItem{"cak": testHexKey + testHexKey}},
		{path: "/interface/ovpn-client", item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"},
			hidden: MikrotikItem{"password": "S3cret035"}},
		{path: "/interface/pppoe-client", item: MikrotikItem{"name": "t047", "interface": "ether4", "disabled": "yes"},
			hidden: MikrotikItem{"password": "S3cret035"}},
		{path: "/interface/sstp-client", item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"},
			hidden: MikrotikItem{"password": "S3cret035"}},
		{path: "/interface/vrrp", item: MikrotikItem{"name": "t047", "interface": "ether4", "vrid": "47", "version": "2",
			"authentication": "ah", "disabled": "yes"}, hidden: MikrotikItem{"password": "S3cr035"}},
		{path: "/interface/wifi", item: MikrotikItem{"name": "t047", "master-interface": "wifi1", "disabled": "yes"},
			hidden: MikrotikItem{"security.passphrase": "S3cret035", "security.eap-password": "S3cret036"}},
		{path: "/interface/wifi/access-list", item: MikrotikItem{"disabled": "yes"}, hidden: MikrotikItem{"passphrase": "S3cret035"}},
		{path: "/interface/wifi/configuration", item: MikrotikItem{"name": "t047", "disabled": "yes"},
			hidden: MikrotikItem{"security.passphrase": "S3cret035", "security.eap-password": "S3cret036"}},
		{path: "/interface/wifi/network", item: MikrotikItem{"ssid": "t047", "disabled": "yes"},
			hidden: MikrotikItem{"security.passphrase": "S3cret035", "security.eap-password": "S3cret036"}},
		{path: "/interface/wifi/security", item: MikrotikItem{"name": "t047", "disabled": "yes"},
			hidden: MikrotikItem{"passphrase": "S3cret035", "eap-password": "S3cret036"}},
		{path: "/interface/wifi/security/multi-passphrase", item: MikrotikItem{"group": "t047", "disabled": "yes"},
			hidden: MikrotikItem{"passphrase": "S3cret035"}},
		{path: "/interface/wireguard", item: MikrotikItem{"name": "t047", "disabled": "yes"}, hidden: MikrotikItem{"private-key": testKey256}},
		{path: "/interface/wireguard/peers", needs: []unsettableNeed{{"/interface/wireguard", MikrotikItem{"name": "t047", "disabled": "yes"}}},
			item:   MikrotikItem{"interface": "t047", "allowed-address": "192.0.2.0/24", "disabled": "yes"},
			hidden: MikrotikItem{"private-key": testKey256, "preshared-key": testKey256}},
		{path: "/interface/wireless/access-list", item: MikrotikItem{"disabled": "yes"},
			either: MikrotikItem{"management-protection-key": "S3cret035", "private-key": testHexKey, "private-pre-shared-key": "S3cret036"}},
		{path: "/interface/wireless/security-profiles", item: MikrotikItem{"name": "t047"},
			either: MikrotikItem{"management-protection-key": "S3cret035", "mschapv2-password": "S3cret036", "static-key-0": testHexKey,
				"static-key-1": testHexKey, "static-key-2": testHexKey, "static-key-3": testHexKey, "static-sta-private-key": testHexKey,
				"supplicant-identity": "S3cret037", "wpa-pre-shared-key": "S3cret038", "wpa2-pre-shared-key": "S3cret039"}},
		{path: "/ip/hotspot/profile", item: MikrotikItem{"name": "t047", "login-by": "mac"},
			hidden: MikrotikItem{"mac-auth-password": "S3cret035"}},
		{path: "/ip/hotspot/user", item: MikrotikItem{"name": "t047", "disabled": "yes"},
			hidden: MikrotikItem{"password": "S3cret035", "otp-secret": "JBSWY3DPEHPK3PXP"}},
		{path: "/ip/ipsec/identity", needs: []unsettableNeed{{"/ip/ipsec/peer", MikrotikItem{"name": "t047", "address": "192.0.2.1/32",
			"disabled": "yes"}}},
			item:   MikrotikItem{"peer": "t047", "auth-method": "pre-shared-key-xauth", "username": "u", "disabled": "yes"},
			hidden: MikrotikItem{"secret": "S3cret035", "password": "S3cret036"}},
		{path: "/ip/ipsec/peer", item: MikrotikItem{"name": "t047", "address": "192.0.2.1/32", "exchange-mode": "ike2", "disabled": "yes"},
			hidden: MikrotikItem{"ppk-secret": testHexKey + testHexKey}},
		{path: "/ip/ipsec/key/psk", needs: []unsettableNeed{{"/ip/ipsec/peer", MikrotikItem{"name": "t047", "address": "192.0.2.1/32",
			"exchange-mode": "ike2", "disabled": "yes"}}},
			item: MikrotikItem{"peer": "t047", "id": "t047-identity-0001"}, either: MikrotikItem{"key": strings.Repeat("0A", 128)}},
		{path: "/ip/smb/users", item: MikrotikItem{"name": "t047", "disabled": "yes"}, either: MikrotikItem{"password": "S3cret035"}},
		{path: "/ip/socks/users", item: MikrotikItem{"name": "t047", "disabled": "yes"}, either: MikrotikItem{"password": "S3cret035"}},
		{path: "/ip/socksify", item: MikrotikItem{"name": "t047", "disabled": "yes"}, either: MikrotikItem{"socks5-password": "S3cret035"}},
		{path: "/mpls/ldp", since: "7.26", item: MikrotikItem{"lsr-id": "192.0.2.47", "disabled": "yes"},
			hidden: MikrotikItem{"tcp-md5-key": "S3cret035"}},
		{path: "/mpls/ldp/neighbor", since: "7.26", item: MikrotikItem{"transport": "192.0.2.47", "disabled": "yes"},
			hidden: MikrotikItem{"tcp-md5-key": "S3cret035"}},
		{path: "/ppp/l2tp-secret", item: MikrotikItem{"address": "192.0.2.47/32"}, either: MikrotikItem{"secret": "S3cret035"}},
		{path: "/routing/rip/interface-template", needs: []unsettableNeed{{"/routing/rip/instance", MikrotikItem{"name": "t047", "disabled": "yes"}}},
			item: MikrotikItem{"instance": "t047", "disabled": "yes"}, either: MikrotikItem{"password": "S3cret035"}},
		{path: "/routing/rip/keys", item: MikrotikItem{"chain": "t047", "key-id": "47", "disabled": "yes"}, either: MikrotikItem{"key": "S3cret035"}},
		{path: "/ppp/secret", item: MikrotikItem{"name": "t047", "disabled": "yes"}, hidden: MikrotikItem{"password": "S3cret035"}},
		{path: "/radius", item: MikrotikItem{"address": "192.0.2.1", "service": "login", "disabled": "yes"},
			hidden: MikrotikItem{"secret": "S3cret035"}},
		{path: "/routing/bgp/connection",
			needs:  []unsettableNeed{{"/routing/bgp/instance", MikrotikItem{"name": "t047", "as": "65000", "disabled": "yes"}}},
			item:   MikrotikItem{"name": "t047", "instance": "t047", "local.role": "ebgp", "remote.address": "192.0.2.1", "disabled": "yes"},
			hidden: MikrotikItem{"tcp-md5-key": "S3cret035"}},
		{path: "/routing/ospf/interface", needs: ospf, item: MikrotikItem{"area": "t047", "type": "virtual-link", "auth": "md5",
			"auth-id": "1", "disabled": "yes"}, hidden: MikrotikItem{"auth-key": "S3cret035"}},
		{path: "/routing/ospf/interface-template", needs: ospf, item: MikrotikItem{"area": "t047", "auth": "md5", "auth-id": "1",
			"disabled": "yes"}, hidden: MikrotikItem{"auth-key": "S3cret035"}},
		{path: "/snmp/community", item: MikrotikItem{"security": "private", "disabled": "yes"},
			hidden: MikrotikItem{"authentication-password": "S3cret035", "encryption-password": "S3cret036"},
			shown:  MikrotikItem{"name": "t047"}},
		{path: "/system/keymat-provider", item: MikrotikItem{"name": "t047", "type": "hkdf", "key-size": "128"},
			hidden: MikrotikItem{"hkdf-secret": strings.Repeat("0A", 32)}},
		{path: "/system/ntp/key", item: MikrotikItem{"key-id": "47"}, either: MikrotikItem{"key-val": "S3cret035"}},
		{path: "/tool/romon/port", item: MikrotikItem{"interface": "ether4", "disabled": "yes"},
			hidden: MikrotikItem{"secrets": "S3cret035,S3cret036"}},
		{path: "/user-manager/router", item: MikrotikItem{"name": "t047", "address": "192.0.2.47", "disabled": "yes"},
			hidden: MikrotikItem{"shared-secret": "S3cret035"}},
		{path: "/user-manager/user", item: MikrotikItem{"name": "t047", "disabled": "yes"},
			hidden: MikrotikItem{"password": "S3cret035", "otp-secret": "JBSWY3DPEHPK3PXP"},
			shown:  MikrotikItem{"attributes": "Framed-IP-Address:192.0.2.9"}},
		{path: "/user-manager/user/group", item: MikrotikItem{"name": "t047"},
			shown: MikrotikItem{"attributes": "Framed-IP-Address:192.0.2.9"}},
		{path: "/zerotier", item: MikrotikItem{"name": "t047", "port": "9995", "disabled": "yes"}, hidden: MikrotikItem{"identity": ""}},
	}
	for _, menu := range []string{"/ip/dhcp-client/option", "/ip/dhcp-server/option", "/ipv6/dhcp-client/option", "/ipv6/dhcp-server/option"} {
		items = append(items, secretItem{path: menu, item: MikrotikItem{"name": "t047", "code": "250", "value": "'S3cret035'"},
			shown: MikrotikItem{"raw-value": ""}})
	}
	items = append(items, secretItem{path: "/ipv6/dhcp-relay/option", item: MikrotikItem{"name": "t047", "code": "65047", "value": "'S3cret035'"},
		either: MikrotikItem{"raw-value": ""}})
	for menu, more := range map[string]MikrotikItem{
		"/interface/6to4": {}, "/interface/eoip": {"tunnel-id": "47", "allow-fast-path": "no"},
		"/interface/eoipv6": {"tunnel-id": "47", "remote-address": "2001:db8::1", "local-address": "2001:db8::2"},
		"/interface/gre":    {"allow-fast-path": "no"}, "/interface/ipip": {"allow-fast-path": "no"},
		"/interface/gre6":   {"remote-address": "2001:db8::1", "local-address": "2001:db8::2"},
		"/interface/ipipv6": {"remote-address": "2001:db8::1", "local-address": "2001:db8::2"},
	} {
		item := MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "local-address": "192.0.2.2", "disabled": "yes"}
		maps.Copy(item, more)
		items = append(items, secretItem{path: menu, item: item, hidden: MikrotikItem{"ipsec-secret": "S3cret035"}})
	}
	return items
}

// secretSettings are the sensitive attributes of menus with one item. RouterOS
// hides them also when they are not set, so they are only read.
var secretSettings = []secretItem{
	{path: "/container/config", hidden: MikrotikItem{"password": ""}},
	{path: "/interface/l2tp-server/server", hidden: MikrotikItem{"ipsec-secret": ""}},
	{path: "/snmp", shown: MikrotikItem{"trap-community": ""}},
	{path: "/tool/e-mail", hidden: MikrotikItem{"password": ""}},
	{path: "/tool/romon", hidden: MikrotikItem{"secrets": ""}},
	{path: "/tool/sms", either: MikrotikItem{"secret": "", "sim-pin": ""}},
	{path: "/tr069-client", either: MikrotikItem{"connection-request-password": "", "password": ""}},
	{path: "/user-manager/advanced", hidden: MikrotikItem{"paypal-password": "", "web-private-password": ""},
		shown: MikrotikItem{"paypal-signature": ""}},
}

// secretsNotRead are the sensitive attributes TestAccHiddenSecretFields does not
// read, by the reason. The provider treats them as the others.
var secretsNotRead = map[string][]string{
	"not measured: a removal without deleteMqttBroker leaves the package iot without an answer": {
		"/iot/mqtt/brokers password",
	},
	"RouterOS does not report it to anybody": {
		"/user password",
	},
	"RouterOS shows it (measured on 7.25.3); a public key": {
		"/user/ssh-keys key",
	},
	"not measured: needs a radio, a modem or a 60 GHz interface": {
		"/interface/lte pin",
		"/interface/w60g password",
		"/interface/wireless nv2-preshared-key",
		"/interface/wireless nv2-sync-secret",
	},
	"not measured: needs a container": {
		"/container env",
		"/container env-current",
	},
	"not measured: RouterOS takes it from the text of the app": {
		"/app default-credentials",
	},
	"not measured: needs a SCEP server": {
		"/certificate challenge-password",
		"/certificate scep-url",
	},
	"not measured: needs a DHCP client": {
		"/ip/dhcp-server/lease reconfigure-key",
	},
}

// Every sensitive attribute is measured by TestAccHiddenSecretFields or is
// listed with the reason.
func TestSecretItems(t *testing.T) {
	staticTestSetVersion(t)
	have, used := map[string]bool{}, map[string]bool{}
	for _, i := range append(secretItems(), secretSettings...) {
		for _, fields := range []MikrotikItem{i.hidden, i.shown, i.either} {
			for f := range fields {
				have[i.path+" "+f] = true
			}
		}
	}
	reasons := map[string]string{}
	for reason, fields := range secretsNotRead {
		for _, f := range fields {
			if have[f] {
				t.Errorf("secretsNotRead has %s, and the test reads it", f)
			}
			reasons[f] = reason
		}
	}
	resources := Provider().ResourcesMap
	never := slices.Concat(slices.Collect(maps.Values(neverRead))...)
	secretAttributes(resources, func(name, attribute string, attr *schema.Schema) {
		if slices.Contains(never, name+"."+attribute) {
			return
		}
		key := GetMetadata(resources[name].Schema).Path + " " + routerOSField(resources[name])(attribute)
		used[key] = true
		if attr.Type == schema.TypeMap {
			key += ".passphrase"
			used[key], used[strings.TrimSuffix(key, "passphrase")+"eap-password"] = true, true
		}
		if !have[key] && reasons[key] == "" {
			t.Errorf("%s of %s (%s): add it to secretItems, or to secretsNotRead with the reason", attribute, name, key)
		}
	})
	for key := range have {
		if !used[key] {
			t.Errorf("secretItems has %s, which is not sensitive", key)
		}
	}
	for key := range reasons {
		if !used[key] {
			t.Errorf("secretsNotRead has %s, which is not sensitive", key)
		}
	}
}

// What a login without the policy sensitive gets for a secret: exactly the
// asterisks keepHidden looks for, or the secret, and never nothing, which would
// be a secret that is not set. Any other field with asterisks has to be
// sensitive, or the state would get them.
func TestAccHiddenSecretFields(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	sensitive := map[string]bool{}
	resources := Provider().ResourcesMap
	secretAttributes(resources, func(name, attribute string, _ *schema.Schema) {
		sensitive[GetMetadata(resources[name].Schema).Path+" "+routerOSField(resources[name])(attribute)] = true
	})
	inProvider := map[string]bool{}
	for _, r := range resources {
		for name := range r.Schema {
			inProvider[GetMetadata(r.Schema).Path+" "+routerOSField(r)(name)] = true
		}
	}
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			low := testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
			check := func(t *testing.T, i secretItem, all, got MikrotikItem) {
				t.Helper()
				for f, v := range got {
					attribute, _, _ := strings.Cut(f, ".")
					if key := i.path + " " + attribute; v == hiddenSecret && inProvider[key] && !sensitive[key] {
						t.Errorf("%s: RouterOS hides %s, which is not sensitive", i.path, f)
					}
				}
				for f := range i.hidden {
					if _, ok := all[f]; !ok || got[f] != hiddenSecret {
						t.Errorf("%s: %s is not hidden (reported: %v, of the value itself: %v)", i.path, f, got[f] != "", got[f] == all[f])
					}
				}
				for f := range i.shown {
					if _, ok := got[f]; !ok || got[f] != all[f] {
						t.Errorf("%s: %s is not shown (hidden: %v)", i.path, f, got[f] == hiddenSecret)
					}
				}
				for f := range i.either {
					if v, ok := got[f]; !ok || v != hiddenSecret && v != all[f] {
						t.Errorf("%s: %s is neither hidden nor shown (reported: %v)", i.path, f, ok)
					}
					t.Logf("%s: %s hidden: %v", i.path, f, got[f] == hiddenSecret)
				}
			}
			for n, i := range append(secretItems(), secretSettings...) {
				t.Run(fmt.Sprintf("%02d%s", n, strings.ReplaceAll(i.path, "/", ".")), func(t *testing.T) {
					if i.since != "" && !testCheckMinVersion(t, i.since) {
						t.Skipf("RouterOS %s and later have it", i.since)
					}
					var id *ItemId
					if i.item != nil {
						for _, fields := range []MikrotikItem{i.hidden, i.shown, i.either} {
							for f, v := range fields {
								if v != "" {
									i.item[f] = v
								}
							}
						}
						u := addUnsettableItem(t, c, i.path, unsettableMenu{needs: i.needs, item: i.item})
						id = &ItemId{Id, u.id}
					}
					var read [2]MikrotikItem
					for n, client := range []Client{c, low} {
						res, err := ReadItems(id, i.path, client)
						if err != nil && strings.Contains(err.Error(), "no such command") {
							t.Skip("not on this router")
						}
						if err != nil || len(*res) != 1 {
							t.Fatalf("%s: %v, %d items", i.path, err, len(*res))
						}
						read[n] = (*res)[0]
					}
					check(t, i, read[0], read[1])
				})
			}
		})
	}
}

// Terraform with a login without the policy sensitive.
func TestAccHiddenSecrets(t *testing.T) {
	const (
		secret   = "routeros_ppp_secret.test"
		security = "routeros_wifi_configuration.test"
		tunnel   = "routeros_interface_wireguard.test"
		ports    = "routeros_tool_romon_port.test"
	)
	config := func(password, passphrase, comment string) string {
		if password != "" {
			password = "password = \"" + password + "\""
		}
		return fmt.Sprintf(`%s
resource "routeros_ppp_secret" "test" {
  name    = "t035"
  comment = %[4]q
  %[2]s
}

resource "routeros_wifi_configuration" "test" {
  name = "t035"
  ssid = %[4]q
  security = {
    passphrase = %[3]q
    wps        = "disable"
  }
}

resource "routeros_interface_wireguard" "test" {
  name     = "t035"
  comment  = %[4]q
  disabled = true
}

resource "routeros_tool_romon_port" "test" {
  interface = "ether4"
  comment   = %[4]q
  disabled  = true
  secrets   = [%[3]q, "t035-second"]
}
`, providerConfig, password, passphrase, comment)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			if os.Getenv(resource.EnvTfAcc) == "" {
				t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
			}
			testRequireTestRouter(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			full := map[string]string{"ROS_USERNAME": os.Getenv("ROS_USERNAME"), "ROS_PASSWORD": os.Getenv("ROS_PASSWORD")}
			testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
			// onRouter checks a field with the login of the tests, which sees the secrets.
			var key string
			onRouter := func(address, path, field string, want *string) resource.TestCheckFunc {
				return func(s *terraform.State) error {
					res, err := ReadItems(&ItemId{Id, s.RootModule().Resources[address].Primary.ID}, path, c)
					if err != nil || len(*res) != 1 {
						return fmt.Errorf("%s: %v, %d items", path, err, len(*res))
					}
					if got := (*res)[0][field]; got != *want {
						return fmt.Errorf("%s: %s of the router is another one (empty: %v, asterisks: %v)", path, field, got == "", got == hiddenSecret)
					}
					return nil
				}
			}
			// secrets checks the state and the router.
			secrets := func(password, passphrase, comment string) resource.TestCheckFunc {
				both := passphrase + ",t035-second"
				return resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(secret, "password", password),
					resource.TestCheckResourceAttr(security, "security.passphrase", passphrase),
					resource.TestCheckResourceAttr(security, "security.wps", "disable"),
					resource.TestCheckResourceAttr(ports, "secrets.0", passphrase),
					resource.TestCheckResourceAttr(ports, "secrets.1", "t035-second"),
					resource.TestCheckResourceAttr(secret, "comment", comment),
					onRouter(secret, "/ppp/secret", "password", &password),
					onRouter(security, "/interface/wifi/configuration", "security.passphrase", &passphrase),
					onRouter(ports, "/tool/romon/port", "secrets", &both),
				)
			}
			empty := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
			update := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(secret, plancheck.ResourceActionUpdate)}}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ppp/secret", "routeros_ppp_secret"),
				Steps: []resource.TestStep{
					{
						// Each step also ends with a plan that has to be empty.
						Config: config("t035-first", "t035-passphrase", "a"),
						Check: resource.ComposeTestCheckFunc(
							secrets("t035-first", "t035-passphrase", "a"),
							// RouterOS made the key and does not show it: the state has none, and not the asterisks.
							resource.TestCheckResourceAttr(tunnel, "private_key", ""),
							func(s *terraform.State) error {
								res, err := ReadItems(&ItemId{Id, s.RootModule().Resources[tunnel].Primary.ID}, "/interface/wireguard", c)
								if err != nil || len(*res) != 1 || len((*res)[0]["private-key"]) != 44 {
									return fmt.Errorf("no key on the router: %v", err)
								}
								key = (*res)[0]["private-key"]
								return nil
							},
						),
					},
					{
						// Another attribute: the secrets stay.
						Config: config("t035-first", "t035-passphrase", "b"),
						Check: resource.ComposeTestCheckFunc(
							secrets("t035-first", "t035-passphrase", "b"),
							onRouter(tunnel, "/interface/wireguard", "private-key", &key),
						),
					},
					{
						Config: config("t035-other", "t035-changed-too", "b"),
						Check:  secrets("t035-other", "t035-changed-too", "b"),
					},
					{
						ResourceName:      secret,
						ImportState:       true,
						ImportStateId:     "t035",
						ImportStateVerify: true,
						// RouterOS reports the caller-id empty. An import has it, as every value that the
						// router reports, and the record of the configuration has not (TestImportOfEmptyValues).
						ImportStateVerifyIgnore: []string{"caller_id", "password"},
						ImportStateCheck: func(states []*terraform.InstanceState) error {
							if v := states[0].Attributes["password"]; v != "" {
								return fmt.Errorf("the state has a password after the import (asterisks: %v)", v == hiddenSecret)
							}
							return nil
						},
					},
				},
			})
			resource.Test(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ppp/secret", "routeros_ppp_secret"),
				Steps: []resource.TestStep{
					{
						// The item is on the router already. The import has no secret, so the plan shows an update, once.
						PreConfig: func() {
							if _, err := CreateItem(t.Context(), MikrotikItem{"name": "t035", "comment": "a", "password": "t035-router"},
								"/ppp/secret", c); err != nil {
								t.Fatal(err)
							}
						},
						Config: config("t035-first", "t035-passphrase", "a") + `
import {
  to = routeros_ppp_secret.test
  id = "t035"
}
`,
						ConfigPlanChecks: update,
						Check:            secrets("t035-first", "t035-passphrase", "a"),
					},
					{
						// Changed on the router: not seen by this login, and by one with the policy.
						PreConfig: func() {
							items, err := ReadItems(&ItemId{Name, "t035"}, "/ppp/secret", c)
							if err != nil || len(*items) != 1 {
								t.Fatalf("%v, %d items", err, len(*items))
							}
							if _, err := UpdateItem(&ItemId{Id, (*items)[0].GetID(Id)}, "/ppp/secret", MikrotikItem{"password": "t035-router"}, c); err != nil {
								t.Fatal(err)
							}
						},
						Config:           config("t035-first", "t035-passphrase", "a"),
						ConfigPlanChecks: empty,
					},
					{
						PreConfig: func() {
							for k, v := range full {
								t.Setenv(k, v)
							}
						},
						Config:           config("t035-first", "t035-passphrase", "a"),
						ConfigPlanChecks: update,
						Check:            secrets("t035-first", "t035-passphrase", "a"),
					},
				},
			})
		})
	}
}

// testAccHiddenSecretsRelease is the release the test below starts from. It saves
// the asterisks in the state, as 2.13.0 does, but does not send them for a secret
// that is left out, as releases up to 2.11.0 did.
const testAccHiddenSecretsRelease = "2.12.0"

// The old state has the asterisks. The new provider sets a secret of the
// configuration once, and one that is no longer there stays on the router.
func TestAccHiddenSecretsFromRelease(t *testing.T) {
	// As in testAccStateUpgradeFromRelease.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	const (
		kept      = "routeros_ppp_secret.kept"
		left      = "routeros_ppp_secret.left"
		gre       = "routeros_interface_gre.left"
		security  = "routeros_wifi_configuration.kept"
		wireguard = "routeros_interface_wireguard.made"
	)
	config := func(password, ipsec string) string {
		return fmt.Sprintf(`%s
resource "routeros_ppp_secret" "kept" {
  name     = "t035kept"
  password = "t035-kept"
}

resource "routeros_ppp_secret" "left" {
  name = "t035left"
  %s
}

resource "routeros_interface_gre" "left" {
  name            = "t035"
  local_address   = "192.0.2.2"
  remote_address  = "192.0.2.1"
  allow_fast_path = false
  disabled        = true
  %s
}

resource "routeros_wifi_configuration" "kept" {
  name = "t035"
  security = {
    passphrase = "t035-passphrase"
    wps        = "disable"
  }
}

resource "routeros_interface_wireguard" "made" {
  name     = "t035wg"
  disabled = true
}
`, providerConfig, password, ipsec)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			if os.Getenv(resource.EnvTfAcc) == "" {
				t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
			}
			testRequireTestRouter(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
			release := map[string]resource.ExternalProvider{"routeros": {Source: "forthal/routeros", VersionConstraint: testAccHiddenSecretsRelease}}
			before := config(`password = "t035-left"`, `ipsec_secret = "t035-ipsec"`)
			after := config("", "")
			onRouter := func(address, path, field, want string) resource.TestCheckFunc {
				return func(s *terraform.State) error {
					res, err := ReadItems(&ItemId{Id, s.RootModule().Resources[address].Primary.ID}, path, c)
					if err != nil || len(*res) != 1 {
						return fmt.Errorf("%s: %v, %d items", path, err, len(*res))
					}
					if got := (*res)[0][field]; got != want {
						return fmt.Errorf("%s: %s of the router is another one (empty: %v, asterisks: %v)", path, field, got == "", got == hiddenSecret)
					}
					return nil
				}
			}
			resource.Test(t, resource.TestCase{
				PreCheck:     func() { testAccPreCheck(t) },
				CheckDestroy: testCheckResourceDestroy("/ppp/secret", "routeros_ppp_secret"),
				Steps: []resource.TestStep{
					{
						ExternalProviders:  release,
						Config:             before,
						ExpectNonEmptyPlan: true, // of the asterisks, on every plan
					},
					{
						ExternalProviders:  release,
						RefreshState:       true,
						ExpectNonEmptyPlan: true,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(kept, "password", hiddenSecret),
							resource.TestCheckResourceAttr(left, "password", hiddenSecret),
							resource.TestCheckResourceAttr(gre, "ipsec_secret", hiddenSecret),
							resource.TestCheckResourceAttr(security, "security.passphrase", hiddenSecret),
							resource.TestCheckResourceAttr(wireguard, "private_key", hiddenSecret),
						),
					},
					{
						ProtoV5ProviderFactories: testAccProviderFactories,
						Config:                   after,
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(kept, plancheck.ResourceActionUpdate),
							plancheck.ExpectResourceAction(security, plancheck.ResourceActionUpdate),
							plancheck.ExpectResourceAction(left, plancheck.ResourceActionNoop),
							plancheck.ExpectResourceAction(gre, plancheck.ResourceActionNoop),
							plancheck.ExpectResourceAction(wireguard, plancheck.ResourceActionNoop),
						}},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(kept, "password", "t035-kept"),
							resource.TestCheckResourceAttr(left, "password", ""),
							resource.TestCheckResourceAttr(gre, "ipsec_secret", ""),
							resource.TestCheckResourceAttr(security, "security.passphrase", "t035-passphrase"),
							resource.TestCheckResourceAttr(wireguard, "private_key", ""),
							onRouter(kept, "/ppp/secret", "password", "t035-kept"),
							onRouter(left, "/ppp/secret", "password", "t035-left"),
							onRouter(gre, "/interface/gre", "ipsec-secret", "t035-ipsec"),
							onRouter(security, "/interface/wifi/configuration", "security.passphrase", "t035-passphrase"),
						),
					},
					testAccStepNoChange(after),
				},
			})
		})
	}
}
