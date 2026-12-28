package routeros

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// RouterOS does not let go of an interface whose MTU was changed, so each change of it is a new interface, also the
// removal from the configuration. Another name or comment is not.
func TestXfrmReplacedForMtu(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		mtu     cty.Value
		comment string
		want    bool
	}{
		"another mtu":     {cty.NumberIntVal(1300), "a", true},
		"mtu left out":    {cty.NullVal(cty.Number), "a", true},
		"another comment": {cty.NumberIntVal(1280), "b", false},
	} {
		diff, err := staticTestDiff(ResourceInterfaceXfrm(), &sdkterraform.InstanceState{ID: "*1", Attributes: map[string]string{
			"id": "*1", "name": "a", "mtu": "1280", "comment": "a"}},
			map[string]cty.Value{"name": cty.StringVal("a"), "mtu": tt.mtu, "comment": cty.StringVal(tt.comment)})
		if err != nil || diff == nil || diff.RequiresNew() != tt.want {
			t.Errorf("%s: the plan is %v with error %v, want a new interface: %v", name, diff, err, tt.want)
		}
	}
}
