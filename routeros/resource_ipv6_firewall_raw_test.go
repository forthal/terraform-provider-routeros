package routeros

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// What the resource has from the other firewall menus, and the fake router does not
// show: one `!` for a whole list, and the traffic class in hexadecimal.
func TestIpv6FirewallRawAsOtherFirewalls(t *testing.T) {
	r := ResourceIpv6FirewallRaw()
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{})
	d.SetId("*1")
	if diags := MikrotikResourceDataToTerraform(MikrotikItem{".id": "*1", "chain": "prerouting", "dst-port": "!80,443"}, r.Schema, d); diags.HasError() {
		t.Fatal(diags)
	}
	if got := d.Get("dst_port").(*schema.Set); got.Len() != 2 || !got.Contains("!80") || !got.Contains("!443") {
		t.Errorf("!80,443 is read as %v", got.List())
	}
	d, err := schema.InternalMap(r.Schema).Data(d.State(), &sdkterraform.InstanceDiff{RawConfig: rawConfigFor(r, map[string]cty.Value{
		"dst_port": cty.SetVal([]cty.Value{cty.StringVal("!80"), cty.StringVal("!443")}),
	})})
	if err != nil {
		t.Fatal(err)
	}
	if item, _ := TerraformResourceDataToMikrotik(r.Schema, d); item["dst-port"] != "!80,443" && item["dst-port"] != "!443,80" {
		t.Errorf("two ports with a ! are sent as %q", item["dst-port"])
	}
	if same := r.Schema["tos"].DiffSuppressFunc; same == nil || !same("tos", "0x10", "16", d) || same("tos", "0x10", "10", d) {
		t.Error("tos: 16 is 0x10, and 10 is not")
	}
}
