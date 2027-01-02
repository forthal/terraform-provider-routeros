package routeros

import (
	"context"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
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

// refuseEmptyAddresses refuses addresses = [], which RouterOS turns into ::/0. Terraform asks in the plan, and for a list that
// it did not know then once more in the apply, before the resource sends anything.
func refuseEmptyAddresses(_ context.Context, req schema.ValidateResourceConfigFuncRequest, resp *schema.ValidateResourceConfigFuncResponse) {
	if req.RawConfig.IsNull() || !req.RawConfig.IsKnown() {
		return
	}
	addresses := req.RawConfig.GetAttr("addresses")
	if addresses.IsNull() || !addresses.IsWhollyKnown() || addresses.LengthInt() > 0 {
		return
	}
	resp.Diagnostics = append(resp.Diagnostics, diag.Diagnostic{
		Severity:      diag.Error,
		AttributePath: cty.GetAttrPath("addresses"),
		Summary:       "addresses is empty, and RouterOS would let everybody use the community",
		Detail: "RouterOS turns an empty list into ::/0, which is every address. Write the addresses or networks that may ask, " +
			"such as [\"192.0.2.10\", \"2001:db8::/64\"]. If everybody may, write [\"::/0\"].",
	})
}

// https://help.mikrotik.com/docs/display/ROS/SNMP#SNMP-CommunityProperties
func ResourceSNMPCommunity() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/snmp/community"),
		MetaId:           PropId(Id),

		"addresses": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Set of IP (v4 or v6) addresses or CIDR networks from which connections to SNMP server are allowed. " +
				"**Without this line a new community answers everybody**, as RouterOS gives it `::/0`. It does the same with " +
				"an empty list, so the provider refuses `[]`: write the addresses, or `[\"::/0\"]` for everybody.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
				ValidateFunc: validation.Any(
					validation.IsIPv4Address,
					validation.IsIPv6Address,
					validation.IsCIDRNetwork(0, 128),
				),
			},
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual), // RouterOS has 192.0.2.10 as 192.0.2.10/32.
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

		ValidateRawResourceConfigFuncs: []schema.ValidateRawResourceConfigFunc{refuseEmptyAddresses},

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
