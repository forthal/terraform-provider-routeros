package routeros

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Every attribute RouterOS takes a MAC address in, as the syntax dumps say,
// takes it in all the forms RouterOS takes, and compares them.
func TestMacAddressForms(t *testing.T) {
	syntax := map[string]string{} // of a menu and an argument
	for _, dump := range readSyntaxDumps(t) {
		for key, arg := range dump {
			if b, _ := json.Marshal(arg.Syntax); strings.Contains(string(b), "(MAC address)") {
				syntax[key] = string(b)
			}
		}
	}
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	count := 0
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		names := map[string]string{}
		for k, v := range AttributeDrift(RouterOSVersion, path) {
			names[k] = v
		}
		if ts, ok := r.Schema[MetaTransformSet]; ok {
			for k, v := range loadTransformSet(ts.Default.(string), false) {
				names[k] = v
			}
		}
		ty := r.CoreConfigSchema().ImpliedType()
		for key, attr := range r.Schema {
			field := key
			if n, ok := names[key]; ok {
				field = n
			}
			s, ok := syntax[path+" "+SnakeToKebab(field)]
			if !ok || attr.Computed && !attr.Optional {
				continue
			}
			if path == "/interface/ethernet" && key == "power_cycle_ping_address" {
				continue // an IP or a MAC address; no test router has it
			}
			count++
			router, forms := "02:00:00:00:01:0A", []string{"02:00:00:00:01:0a", "02-00-00-00-01-0a", "0200.0000.010A", "02.00.00.00.01.0a",
				"02000000010a", "2:0:0:0:1:a", "020000-00010a", "0200:0000:010a"}
			if strings.Contains(s, "Address/Mask") {
				router += "/FF:FF:FF:FF:FF:00"
				for i := range forms {
					forms[i] += "/ff-ff-ff-ff-ff-00"
				}
			}
			value := func(v string) cty.Value {
				switch attr.Type {
				case schema.TypeSet:
					return cty.SetVal([]cty.Value{cty.StringVal(v)})
				case schema.TypeList:
					return cty.ListVal([]cty.Value{cty.StringVal(v)})
				}
				return cty.StringVal(v)
			}
			check := func(router, config, want string) {
				t.Helper()
				if attr.ValidateFunc != nil {
					if _, errs := attr.ValidateFunc(config, key); len(errs) > 0 {
						t.Errorf("%s: %s = %s: RouterOS takes it, and the provider does not: %v", name, key, config, errs)
						return
					}
				}
				state := nullAttributes(ty)
				state["id"], state[key] = cty.StringVal("*1"), value(router)
				if got := planAttribute(t, server, name, ty, cty.ObjectVal(state), key, value(config)); !got.RawEquals(value(want)) {
					t.Errorf("%s: %s = %s on the router, %s in the configuration: planned %#v", name, key, router, config, got)
				}
			}
			for _, form := range forms {
				check(router, form, router)
				if strings.Contains(s, "[!]") && attr.Type == schema.TypeString {
					check("!"+router, "!"+form, "!"+router)
					check(router, "!"+form, "!"+form)
				}
			}
			other := strings.Replace(forms[1], "0a", "0b", 1)
			check(router, other, other)
		}
	}
	if count < 50 {
		t.Errorf("only %d attributes with a MAC address found", count)
	}
}

// The attributes of macAttributes exist.
func TestMacAttributes(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		for key := range r.Schema {
			seen[path+" "+key] = true
		}
	}
	for path, keys := range macAttributes {
		for _, key := range keys {
			if !seen[path+" "+key] {
				t.Errorf("no resource has %s %s", path, key)
			}
		}
	}
}

func TestMacEqual(t *testing.T) {
	const mac = "02:00:00:00:01:0A"
	for _, c := range []struct {
		router, config string
		same           bool
	}{
		{mac, mac, true},
		{mac, "02-00-00-00-01-0a", true},
		{mac, "0200.0000.010a", true},
		{mac, "02.00.00.00.01.0a", true},
		{mac, "02.00.00.00.01.0b", false},
		{mac, "02000000010a", true},
		{mac, "02.00-00.00.01.0a", false},
		{mac, "2:0:0:0:1:a", true},
		{mac, "2-0-0-0-1-a", true},
		{mac, "2.0.0.0.1.a", true},
		{mac, "02:0:00:0:1:0a", true},
		{mac, "2:0:0:0:1:b", false},
		{mac, "020000-00010a", true},
		{mac, "020000:00010a", true},
		{mac, "020000.00010a", true},
		{mac, "0200:0000:010a", true},
		{mac, "0200-0000-010a", true},
		{mac, "002:0:0:0:1:a", false},
		{mac + "/FF:FF:FF:FF:00:00", "2:0:0:0:1:a/ffff:ffff:0000", true},
		{mac + "/FF:FF:FF:00:00:00", "020000-00010a/ffffff-000000", true},
		{"20:00:00:00:10:0A", "200:0:10a", false},
		{mac, "02-00-00-00-01-0b", false},
		{mac + "/FF:FF:FF:00:00:00", "02-00-00-00-01-0a/ff-ff-ff-00-00-00", true},
		{mac + "/FF:FF:FF:00:00:00", "02-00-00-00-01-0a/ff-ff-ff-ff-00-00", false},
		{mac + "/FF:FF:FF:00:00:00", "02-00-00-00-01-0b/ff-ff-ff-00-00-00", false},
		{mac + "/FF:FF:FF:FF:FF:FF", mac, false},
		{"!" + mac, "!02-00-00-00-01-0a", true},
		{"!" + mac, mac, false},
		{mac, "!" + mac, false},
		{"", mac, false},
		{mac, "", false},
		{"auto", "auto", true},
		{"auto", mac, false},
		{mac, "auto", false},
	} {
		if same := macEqual("", c.router, c.config, nil); same != c.same {
			t.Errorf("%q on the router, %q in the configuration: same is %v", c.router, c.config, same)
		}
	}
}

// A list of MAC addresses is the same in another form, and not with another address.
func TestMacListEqual(t *testing.T) {
	r := &schema.Resource{Schema: map[string]*schema.Schema{
		"macs": {Type: schema.TypeSet, Optional: true, Elem: ListElem(), DiffSuppressFunc: macListEqual}}}
	old := []string{"02:00:00:00:01:0A", "02:00:00:00:01:0B"}
	for _, c := range []struct {
		config []string
		plans  bool
	}{
		{[]string{"2:0:0:0:1:b", "0200.0000.010a"}, false},
		{[]string{"2:0:0:0:1:b", "0200.0000.010c"}, true},
		{[]string{"02-00-00-00-01-0a"}, true},
		{nil, true},
	} {
		if got := listAttributePlans(t, r, "macs", old, c.config); got != c.plans {
			t.Errorf("%v: a change is planned: %v", c.config, got)
		}
	}
}

// The comparison of macAttributes comes on top of the one an attribute has: a
// MAC address that is left out stays, and is not sent.
func TestMacAddressLeftOut(t *testing.T) {
	const mac = "02:00:00:00:01:0A"
	config := map[string]string{"name": "ether4", "factory_name": "ether4", KeyComment: "new"}
	prior := map[string]string{"id": "*1", "name": "ether4", "factory_name": "ether4", KeyComment: "old", "mac_address": mac}
	client := &queueTypeTestClient{item: MikrotikItem{".id": "*1", "name": "ether4", "default-name": "ether4", "comment": "new",
		"mac-address": mac}}
	sent, after := testApplySent(t, "routeros_interface_ethernet", prior, config, client)
	if v, ok := sent["mac-address"]; ok || sent["comment"] != "new" {
		t.Errorf("sent %v (mac-address %q)", sent, v)
	}
	if got := after["mac_address"]; got.IsNull() || got.AsString() != mac {
		t.Errorf("mac_address is %#v after the update", got)
	}
}
