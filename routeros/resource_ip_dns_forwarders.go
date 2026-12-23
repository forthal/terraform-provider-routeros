package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
  {
    ".id": "*1",
    "disabled": "false",
    "dns-servers": "1.1.1.1",
    "doh-servers": "2.2.2.2",
    "name": "aaa",
    "verify-doh-cert": "false"
  }
*/

// https://help.mikrotik.com/docs/spaces/ROS/pages/37748767/DNS#DNS-Forwarders
func ResourceIpDnsForwarders() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/dns/forwarders"),
		MetaId:           PropId(Id),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		"dns_servers": {
			Type:             schema.TypeSet,
			Optional:         true,
			Elem:             ListElem(),
			Description:      "IP addresses or DNS names of the servers. RouterOS asks them in turn, one query each.",
			DiffSuppressFunc: PrefixListEqual,
		},
		"doh_servers": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        withoutValue(ListElem()),
			Description: "URLs of the DoH servers. RouterOS asks them in turn, one query each.",
		},
		KeyName: PropName("Forwarder name."),
		"verify_doh_cert": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Specifies whether to validate the DoH server, when one is being used. Will use the `/certificate` " +
				"list in order to verify server validity.",
		},
	}

	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}
