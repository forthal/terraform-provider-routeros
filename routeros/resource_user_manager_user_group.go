package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
{
    ".id": "*1",
    "attributes": "Mikrotik-Wireless-Comment:Test Group,Mikrotik-Wireless-VLANID:100",
    "default": "false",
    "default-name": "",
    "inner-auths": "ttls-pap,ttls-chap,ttls-mschap1,ttls-mschap2,peap-mschap2",
    "name": "test",
    "outer-auths": "pap,chap,mschap1,mschap2,eap-tls,eap-ttls,eap-peap,eap-mschap2"
}

RouterOS 7.26 has allowed-auth-methods and offered-eap-methods instead of inner-auths and outer-auths: it converts
the old fields in a write and does not report them (userGroupOldAuths).
*/

// https://help.mikrotik.com/docs/display/ROS/User+Manager#UserManager-UserGroups
func ResourceUserManagerUserGroup() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/user-manager/user/group"),
		MetaId:           PropId(Id),

		"allowed_auth_methods": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
				ValidateFunc: validation.StringInSlice([]string{"pap", "chap", "mschap1", "mschap2", "eap-tls", "eap-mschap2",
					"eap-ttls-pap", "eap-ttls-chap", "eap-ttls-mschap1", "eap-ttls-mschap2", "eap-peap-mschap2"}, false),
			},
			// RouterOS drops the old fields without an error when a write has both.
			ConflictsWith:    []string{"inner_auths", "outer_auths"},
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
			Description: "A set of allowed authentication methods (`pap`, `chap`, `mschap1`, `mschap2`, `eap-tls`, `eap-mschap2`, " +
				"`eap-ttls-pap`, `eap-ttls-chap`, `eap-ttls-mschap1`, `eap-ttls-mschap2`, `eap-peap-mschap2`). Removing " +
				"the line changes nothing on the router while `offered_eap_methods` is configured. In a group without both, the " +
				"methods follow `inner_auths` and `outer_auths`, and are cleared without those. RouterOS 7.26+.",
		},
		"attributes": {
			Type:        schema.TypeList,
			Optional:    true,
			Sensitive:   true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "A custom set of colon-separated attributes with their values will be added to `Access-Accept` messages for users in this group.",
		},
		KeyComment:     PropCommentRw,
		KeyDefault:     PropDefaultRo,
		KeyDefaultName: PropDefaultNameRo("The default name of the group."),
		"inner_auths": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.StringInSlice([]string{"ttls-pap", "ttls-chap", "ttls-mschap1", "ttls-mschap2", "peap-mschap2"}, false),
			},
			DiffSuppressFunc: userGroupOldAuthsLeftOut,
			Description: "A set of allowed authentication methods for tunneled authentication methods (`ttls-pap`, `ttls-chap`, `ttls-mschap1`, `ttls-mschap2`, `peap-mschap2`)." +
				" Left out, the methods on the router are cleared. " +
				"On RouterOS 7.26 and later use `allowed_auth_methods` and `offered_eap_methods` instead: RouterOS converts this " +
				"value into them, and it is not cleared when one of them is configured. After an `import` block there, only the " +
				"second plan shows the methods that a left out or empty value clears; after `terraform import` the first one does. " +
				"With `ignore_changes` on `outer_auths`, a change of this attribute there also drops the methods that only the new " +
				"attributes can hold, such as `eap-tls` allowed without `tls` offered.",
		},
		KeyName: PropName("Unique name of the group."),
		"offered_eap_methods": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.StringInSlice([]string{"tls", "ttls", "peap", "mschap2"}, false),
			},
			// RouterOS drops the old fields without an error when a write has both.
			ConflictsWith:    []string{"inner_auths", "outer_auths"},
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
			Description: "A set of EAP methods the server offers (`tls`, `ttls`, `peap`, `mschap2`). Removing the line changes " +
				"nothing on the router while `allowed_auth_methods` is configured. In a group without both, the methods follow " +
				"`inner_auths` and `outer_auths`, and are cleared without those. RouterOS 7.26+.",
		},
		"outer_auths": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.StringInSlice([]string{"pap", "chap", "mschap1", "mschap2", "eap-tls", "eap-ttls", "eap-peap", "eap-mschap2"}, false),
			},
			DiffSuppressFunc: userGroupOldAuthsLeftOut,
			Description: "A set of allowed authentication methods (`pap`, `chap`, `mschap1`, `mschap2`, `eap-tls`, `eap-ttls`, `eap-peap`, `eap-mschap2`)." +
				" Left out, the methods on the router are cleared. " +
				"On RouterOS 7.26 and later use `allowed_auth_methods` and `offered_eap_methods` instead: RouterOS converts this " +
				"value into them, and it is not cleared when one of them is configured. After an `import` block there, only the " +
				"second plan shows the methods that a left out or empty value clears; after `terraform import` the first one does.",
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
