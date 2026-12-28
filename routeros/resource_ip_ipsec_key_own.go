package routeros

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// generateIpsecKey makes a key with generate-key, as the menu has no add, and waits for it.
func generateIpsecKey(resSchema map[string]*schema.Schema) schema.CreateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		return ResourceCreateAndWait(ctxSetCrudMethod(ctx, crudGenerateKey), resSchema, d, m, d.Timeout(schema.TimeoutCreate))
	}
}

// renameIpsecKey writes the name alone: RouterOS refuses a set with the size, which only generate-key takes.
func renameIpsecKey(resSchema map[string]*schema.Schema) schema.UpdateContextFunc {
	return DefaultUpdate(schemaWithSkipFields(resSchema, "key_size"))
}
