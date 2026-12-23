package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
  {"max-block-size": "4096", "vrf": "main"}
*/

// ResourceIPTFTPSettings https://wiki.mikrotik.com/Manual:IP/TFTP
func ResourceIpTFTPSettings() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/tftp/settings"),
		MetaId:           PropId(Name),

		"max_block_size": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "Maximum accepted block size value. During transfer " +
				"negotiation phase, RouterOS device will not negotiate larger value " +
				"than this.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyVrf: {
			Type:     schema.TypeString,
			Optional: true,
			Description: "The VRF table the TFTP server listens in. Left out, the value on the router stays; " +
				"to go back to the default, write `main`. RouterOS 7.25+.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}
	return &schema.Resource{
		CreateContext: DefaultSystemCreate(resSchema),
		ReadContext:   DefaultSystemRead(resSchema),
		UpdateContext: DefaultSystemUpdate(resSchema),
		DeleteContext: DefaultSystemDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}
}
