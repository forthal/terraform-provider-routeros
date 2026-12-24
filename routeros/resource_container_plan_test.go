package routeros

import (
	"slices"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// RouterOS cannot change the layer directory of a container, so another one is a
// new container. The replacement deletes the root directory: the same directory
// written differently, none, and one that is not known yet must not plan it.
func TestContainerLayerDirReplaces(t *testing.T) {
	const container = "routeros_container"
	with := func(layerDir string) map[string]string {
		return map[string]string{"name": "t", "file": "t.tar", "interface": "veth1", "layer_dir": layerDir}
	}
	without := with("")
	delete(without, "layer_dir")
	for _, c := range []struct {
		name          string
		router        string // in the state, as release 2.13.0 wrote it, too
		config        map[string]string
		want, planned string
	}{
		{"the form of the router", "/usb1/layers", with("/usb1/layers"), "", "/usb1/layers"},
		{"without the first slash", "/usb1/layers", with("usb1/layers"), "", "/usb1/layers"},
		{"with more slashes", "/usb1/layers", with("//usb1//layers/"), "", "/usb1/layers"},
		{"left out", "/usb1/layers", without, "", "/usb1/layers"},
		{"empty", "/usb1/layers", with(""), "", "/usb1/layers"},
		{"another directory", "/usb1/layers", with("usb1/layers2"), "layer_dir", "usb1/layers2"},
		{"a directory below", "/usb1/layers", with("usb1/layers/a"), "layer_dir", "usb1/layers/a"},
		{"not known yet", "/usb1/layers", with(testUnknown), "", testUnknown},
		{"none on the router, not known yet", "", with(testUnknown), "", testUnknown},
		{"none on the router", "", with("usb1/layers"), "layer_dir", "usb1/layers"},
	} {
		t.Run(c.name, func(t *testing.T) {
			prior := with(c.router)
			prior["id"] = "*1"
			plan := testPlan(t, container, prior, c.config, nameToIdTestClient{})
			var replaces []string
			for _, p := range plan.RequiresReplace {
				replaces = append(replaces, string(p.Steps()[0].(tftypes.AttributeName)))
			}
			var want []string
			if c.want != "" {
				want = []string{c.want, "id"} // the id changes with every replacement
			}
			if !slices.Equal(replaces, want) {
				t.Errorf("replaced for %v, want %v", replaces, want)
			}
			if got := testPlanned(t, container, plan)["layer_dir"]; c.planned == testUnknown && got.IsKnown() ||
				c.planned != testUnknown && !got.RawEquals(cty.StringVal(c.planned)) {
				t.Errorf("layer_dir = %#v in the plan, want %q", got, c.planned)
			}
		})
	}
}
