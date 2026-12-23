package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*2",
    "addresses": "::/0",
    "authentication-password": "",
    "authentication-protocol": "MD5",
    "comment": "Comment",
    "default": "false",
    "disabled": "true",
    "encryption-password": "",
    "encryption-protocol": "DES",
    "name": "private",
    "read-access": "true",
    "security": "none",
    "write-access": "false"
  }
*/

// https://help.mikrotik.com/docs/display/ROS/SNMP#SNMP-CommunityProperties
func ResourceSNMPCommunity() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/snmp/community"),
		MetaId:           PropId(Id),

		"addresses": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "Set of IP (v4 or v6) addresses or CIDR networks from which connections to SNMP server are allowed.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
				ValidateFunc: validation.Any(
					validation.IsIPv4Address,
					validation.IsIPv6Address,
					validation.IsCIDRNetwork(0, 128),
				),
			},
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"authentication_password": {
			Type:        schema.TypeString,
			Optional:    true,
			Sensitive:   true,
			Description: "Password used to authenticate the connection to the server (SNMPv3).",
		},
		"authentication_protocol": {
			Type:         schema.TypeString,
			Optional:     true,
			Default:      "MD5",
			Description:  "The protocol used for authentication (SNMPv3). `SHA256`, `SHA384` and `SHA512` need RouterOS 7.25 or newer.",
			ValidateFunc: validation.StringInSlice([]string{"MD5", "SHA1", "SHA256", "SHA384", "SHA512"}, false),
		},
		KeyComment:  PropCommentRw,
		KeyDefault:  PropDefaultRo,
		KeyDisabled: PropDisabledRw,
		"denied_oids": {
			Type:             schema.TypeSet,
			Optional:         true,
			Elem:             ListElem(),
			Description:      "RouterOS `denied-oids` setting of the community. RouterOS 7.25+.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"encryption_password": {
			Type:        schema.TypeString,
			Optional:    true,
			Sensitive:   true,
			Description: "The password used for encryption (SNMPv3).",
		},
		"encryption_protocol": {
			Type:     schema.TypeString,
			Optional: true,
			Default:  "DES",
			Description: "encryption protocol to be used to encrypt the communication (SNMPv3). AES (see rfc3826) " +
				"available since v6.16.",
			ValidateFunc: validation.StringInSlice([]string{"DES", "AES", "AES256"}, false),
		},

		"name": {
			Type:        schema.TypeString,
			Optional:    true,
			Sensitive:   true, // what SNMP v1 and v2c have for a password
			Description: "Community Name.",
		},
		"read_access": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     true,
			Description: "Whether read access is enabled for this community.",
		},
		"security": {
			Type:         schema.TypeString,
			Optional:     true,
			Default:      "none",
			Description:  "Security features.",
			ValidateFunc: validation.StringInSlice([]string{"authorized", "none", "private"}, false),
		},
		"write_access": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Whether write access is enabled for this community.",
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

		Schema:        resSchema,
		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    ResourceSNMPCommunityV0().CoreConfigSchema().ImpliedType(),
				Upgrade: stateMigrationScalarToList("addresses"),
				Version: 0,
			},
		},
	}, "denied_oids")
}
