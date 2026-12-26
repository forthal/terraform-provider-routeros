package routeros

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// deleteSocks turns the server off. The other values stay on the router, as those of
// each menu of settings.
func deleteSocks(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		path := s[MetaResourcePath].Default.(string)
		if m.(Client).GetTransport() == TransportREST {
			path += "/set"
		}
		if err := m.(Client).SendRequest(crudPost, &URL{Path: path}, MikrotikItem{"enabled": "no"}, nil); err != nil {
			return diag.FromErr(err)
		}
		return SystemResourceDelete(ctx, s, d, m)
	}
}
