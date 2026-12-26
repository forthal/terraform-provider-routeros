package routeros

import (
	"context"
	"fmt"
	"strings"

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

// validateSocksRate refuses a limit of 0: RouterOS takes it for no limit and reports none,
// so each plan would have it again.
func validateSocksRate(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	for part := range strings.SplitSeq(v, "/") {
		if n, err := ParseBitValues(part); err != nil || n != 0 {
			return nil, nil
		}
	}
	return nil, []error{fmt.Errorf("%s = %q is no limit for RouterOS: leave %s out for that", k, v, k)}
}
