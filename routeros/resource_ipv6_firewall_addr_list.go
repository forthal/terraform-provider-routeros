package routeros

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
  {
    ".id": "*1",
		"address": "123:dead::beaf/64",
    "creation-time": "sep/29/2022 07:09:24",
    "disabled": "false",
    "dynamic": "true",
    "list": "AAA",
    "timeout": "0s"
  }
*/

// ResourceIPv6FirewallAddrList https://help.mikrotik.com/docs/display/ROS/Address-lists
// They work more or less the same as IPv4 address lists, except no ranges
func ResourceIPv6FirewallAddrList() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ipv6/firewall/address-list"),
		MetaId:           PropId(Id),

		"address": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "A single IPv6 address or IPv6 CIDR subnet",
			DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
				if old == new {
					return true
				}

				if old == "" || new == "" {
					return false
				}

				return old == fmt.Sprintf("%s/128", new)
			},
		},
		KeyComment: PropCommentRw,
		"creation_time": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Rule creation time",
		},
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"list": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Name for the address list of the added IPv6 address.",
		},
		"timeout": {
			Type:     schema.TypeString,
			Optional: true,
			Description: `Time after address will be removed from address list. If timeout is not specified,
the address will be stored into the address list permanently. An empty text is the same as no line.  
	> Please plan your work logic based on the fact that after the timeout    
	> the resource has been destroyed outside of a Terraform. 

	> RouterOS counts the time down, so a longer ` + "`timeout`" + ` in the configuration looks the same as the
	> time already passed: raising it plans no change. To start a longer time, replace the resource.

	> While the provider replaces the entry, also because this line was removed, the address is not in the
	> list for a moment, and the rules that use the list do not match it.

	> If the entry has a timeout, and the new value is known only during the apply and turns out to be none,
	> the apply fails with "Provider produced inconsistent final plan". It deletes nothing, and the next
	> apply replaces the entry.
`,
			ValidateFunc:     ValidationTimeOr(),
			DiffSuppressFunc: TimeLeftEqual,
		},
	}
	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		CustomizeDiff: replaceWithout("timeout"),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}
