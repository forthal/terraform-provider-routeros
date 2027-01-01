package routeros

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceInterfaceBridgePortPriorityValidateDiagFunc() schema.SchemaValidateDiagFunc {
	return func(i interface{}, p cty.Path) diag.Diagnostics {
		min, max := 0, 240

		v, ok := i.(string)
		if !ok {
			return diag.Diagnostics{
				diag.Diagnostic{
					Severity: diag.Error,
					Summary:  "bad value type",
					Detail:   fmt.Sprintf("Value should be a string: %v (type = %T)", v, v),
				},
			}
		}

		value, err := strconv.ParseInt(v, 0, 64)
		if err != nil {
			return diag.Diagnostics{
				diag.Diagnostic{
					Severity: diag.Error,
					Summary:  err.Error(),
					Detail:   fmt.Sprintf("Value should be dec or hex: %v", v),
				},
			}
		}

		if int(value) < min || int(value) > max {
			return diag.Diagnostics{
				diag.Diagnostic{
					Severity: diag.Error,
					Summary:  "value is out of range",
					Detail:   fmt.Sprintf("Expected `priority` to be in the range (%d - %d), got %v", min, max, v),
				},
			}
		}

		if int(value)&0xF > 0 {
			return diag.Diagnostics{
				diag.Diagnostic{
					Severity: diag.Error,
					Summary:  "wrong priority value",
					Detail:   fmt.Sprintf("Only 4 highest bits can be used in priority, got '%04b %04b'", value&0xFF>>4, value&0xF),
				},
			}
		}

		return nil
	}
}

// bridgePortClearLastTopologyChange empties last_topology_change, which the
// provider no longer reads; without it, state written by an older version
// would keep a value that looks current but never changes again.
func bridgePortClearLastTopologyChange(f func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics,
) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := f(ctx, d, m)
		if diags.HasError() || d.Id() == "" {
			return diags
		}
		if err := d.Set("last_topology_change", ""); err != nil {
			diags = append(diags, diag.FromErr(err)...)
		}
		return diags
	}
}
