package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*2",
    "dynamic": "false",
    "name": "test-pool",
    "prefix": "2001:db8:12::/48",
    "prefix-length": "64"
  }
*/

// https://help.mikrotik.com/docs/display/ROS/IP+Pools#IPPools-IPv6Pool
func ResourceIpv6Pool() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ipv6/pool"),
		MetaId:           PropId(Id),
		MetaSkipFields:   PropSkipFields("expire_time"),
		KeyComment:       PropCommentRw,

		"actual_prefix": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Read-only `actual-prefix` value RouterOS reports.",
		},
		KeyDynamic:  PropDynamicRo,
		KeyInactive: PropInactiveRo,
		KeyName:     PropName("Descriptive name of the pool."),
		"from_pool": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Name of another IPv6 pool from which this pool takes its prefix.",
			AtLeastOneOf: []string{"prefix", "from_pool"},
		},
		"prefix": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Ipv6 address prefix.",
			AtLeastOneOf:     []string{"prefix", "from_pool"},
			ValidateFunc:     validation.IsCIDR,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"prefix_length": {
			Type:         schema.TypeInt,
			Required:     true,
			Description:  "The option represents the prefix size that will be given out to the client.",
			ValidateFunc: validation.IntBetween(1, 128),
		},
		"address_lists": {
			Type:             schema.TypeSet,
			Optional:         true,
			Elem:             ListElem(),
			Description:      "RouterOS `address-lists` setting of the pool (RouterOS 7.26 and later).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	return upgradeStringsToLists(&schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}, "address_lists")
}
