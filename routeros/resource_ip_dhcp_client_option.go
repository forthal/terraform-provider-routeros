package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// ResourceDhcpClient https://help.mikrotik.com/docs/display/ROS/DHCP#DHCP-DHCPClient
func ResourceDhcpClientOption() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/dhcp-client/option"),
		MetaId:           PropId(Id),
		KeyComment:       PropCommentRw,
		"name": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "The name that will be used in dhcp-client.",
		},
		"code": {
			Type:     schema.TypeString,
			Required: true,
			Description: "The dhcp-client option code. A number from 1 to 254, `hostname`, `vendor-specific`, " +
				"`vendor-class-id` or `client-id`.",
			ValidateFunc:     dhcpClientOptionCodes.Validate,
			DiffSuppressFunc: dhcpClientOptionCodes.Equal,
		},
		"value": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "The dhcp-client option",
		},
		"raw_value": {
			Type:      schema.TypeString,
			Computed:  true,
			Sensitive: true,
			Description: "The option value as sent, computed from `value`. Terraform always hides it: it repeats " +
				"`value`, which may come from a sensitive variable.",
		},
	}
	return upgradeNumbersToStrings(&schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}, "code")
}
