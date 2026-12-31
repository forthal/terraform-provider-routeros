package routeros

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestTurnOffAndRemove(t *testing.T) {
	r := ResourceCertificateScepServerRa()
	c := &removalClient{transport: TransportAPI, item: MikrotikItem{".id": "*1", "name": "ra"}}
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{"name": "ra"})
	d.SetId("*1")
	diags := r.DeleteContext(context.Background(), d, c)
	if want := []string{"set /certificate/scep-server/ra disabled=yes", "remove /certificate/scep-server/ra"}; diags.HasError() || !slices.Equal(c.did, want) {
		t.Errorf("did %q, says %v, want %q", c.did, diags, want)
	}
}
