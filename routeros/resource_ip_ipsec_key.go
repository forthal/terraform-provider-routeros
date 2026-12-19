package routeros

import (
	"context"
	"maps"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*1",
    "key-size": "1024", <<<< !!! /ip/ipsec/key/generate-key name=new-key key-size=   2048     4096     8192
    "name": "new-key",
    "private-key": "true",
    "rsa": "true"
  }
*/

// RouterOS 7.20 moved the RSA keys to /ip/ipsec/key/rsa (next to
// /ip/ipsec/key/psk); /ip/ipsec/key/generate-key no longer exists.
const rosIpsecKeyRsa = "7.20"

// https://help.mikrotik.com/docs/display/ROS/IPsec#IPsec-Keys
func ResourceIpIpsecKey() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/ipsec/key"),
		MetaId:           PropId(Id),
		MetaSkipFields:   PropSkipFields("private_key", "rsa"),

		"key_size": {
			Type:             schema.TypeInt,
			Required:         true,
			ForceNew:         true,
			Description:      "Size of this key.",
			ValidateFunc:     validation.IntInSlice([]int{1024, 2048, 4096, 8192}),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyName: PropName(""),
	}

	rsaSchema := maps.Clone(resSchema)
	rsaSchema[MetaResourcePath] = PropResourcePath("/ip/ipsec/key/rsa")
	// The menu depends on the RouterOS version, known once the provider is
	// configured.
	pick := func() map[string]*schema.Schema {
		if rosVersionAtLeast(rosIpsecKeyRsa) {
			return rsaSchema
		}
		return resSchema
	}

	return &schema.Resource{
		Description: "RSA keys (/ip/ipsec/key, /ip/ipsec/key/rsa since RouterOS 7.20, where the key size is " +
			"2048, 4096 or 8192).",
		CreateContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			return ResourceCreateAndWait(ctxSetCrudMethod(ctx, crudGenerateKey), pick(), d, m, d.Timeout(schema.TimeoutCreate))
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			return ResourceRead(ctx, pick(), d, m)
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			return ResourceUpdate(ctx, pick(), d, m)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			return ResourceDelete(ctx, pick(), d, m)
		},

		Importer: &schema.ResourceImporter{
			StateContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
				return ImportStateCustomContext(pick())(ctx, d, m)
			},
		},

		Schema: resSchema,
	}
}
