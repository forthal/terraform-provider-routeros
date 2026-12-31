package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceInterfaceEoipCreateContext(resSchema map[string]*schema.Schema) schema.CreateContextFunc {
	return DefaultValidateCreate(resSchema, func(d *schema.ResourceData) diag.Diagnostics {
		if d.Get("allow_fast_path").(bool) && d.Get("ipsec_secret").(string) != "" {
			return diag.Errorf("can't enable fastpath together with ipsec")
		}
		return nil
	})
}

func resourceInterfaceEoipStateUpgraders(resSchema map[string]*schema.Schema) []schema.StateUpgrader {
	return []schema.StateUpgrader{
		{
			Type:    ResourceInterfaceEoipV0().CoreConfigSchema().ImpliedType(),
			Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
			Version: 0,
		},
	}
}

func resourceInterfaceEoipUpdateContext(resSchema map[string]*schema.Schema) schema.UpdateContextFunc {
	return DefaultValidateUpdate(resSchema, func(d *schema.ResourceData) diag.Diagnostics {
		if d.Get("allow_fast_path").(bool) && d.Get("ipsec_secret").(string) != "" {
			return diag.Errorf("can't enable fastpath together with ipsec")
		}
		return nil
	})
}
