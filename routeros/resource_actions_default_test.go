package routeros

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// What says which item it is finds the item, and is never sent: RouterOS made the item
// with it.
func TestDefaultCreateUpdateBy(t *testing.T) {
	const menu = "/queue/interface"
	f := &fakeRouter{version: fakeVersion, settings: map[string]bool{menu: true}, keys: map[string]string{menu: "parent-interface"},
		menus: map[string][]MikrotikItem{menu: {
			{".id": "*1", "parent-interface": "ether1", "queue": "default"},
			{".id": "*2", "parent-interface": "ether2", "queue": "default"},
		}}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c, diags := testNewClient(t, map[string]interface{}{"hosturl": srv.URL, "routeros_version": fakeVersion})
	if diags.HasError() {
		t.Fatal(diags)
	}
	s := map[string]*schema.Schema{
		MetaResourcePath:   PropResourcePath(menu),
		MetaId:             PropId(Id),
		"parent_interface": {Type: schema.TypeString, Required: true, ForceNew: true},
		"queue":            {Type: schema.TypeString, Optional: true},
	}
	d := schema.TestResourceDataRaw(t, s, map[string]interface{}{"parent_interface": "ether2", "queue": "small"})
	if diags := DefaultCreateUpdateBy(s, "parent_interface")(context.Background(), d, c); diags.HasError() {
		t.Fatal(diags)
	}
	if d.Id() != "*2" || d.Get("parent_interface") != "ether2" || f.menus[menu][0]["queue"] != "default" || f.menus[menu][1]["queue"] != "small" {
		t.Errorf("id %q, %v", d.Id(), f.menus[menu])
	}
	d = schema.TestResourceDataRaw(t, s, map[string]interface{}{"parent_interface": "ether9", "queue": "small"})
	diags = DefaultCreateUpdateBy(s, "parent_interface")(context.Background(), d, c)
	if want := "no item with parent-interface=ether9 in /queue/interface"; len(diags) != 1 || diags[0].Summary != want {
		t.Errorf("an interface that is not there: want %q, got %v", want, diags)
	}
	// The fake router tells: with the key it refuses the write.
	if diags := createUpdateBy(s, "parent_interface", true)(context.Background(), d, c); !diags.HasError() {
		t.Error("the fake router takes the key")
	}
}
