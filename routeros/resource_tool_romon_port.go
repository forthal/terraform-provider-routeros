package routeros

import (
	"context"
	"fmt"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*2",
    "comment": "uplink",
    "cost": "200",
    "disabled": "false",
    "dynamic": "false",
    "forbid": "false",
    "interface": "ether2",
    "secrets": "first,second"
  }
*/

// romonAllPorts is the interface of the entry every router has. RouterOS
// refuses to add, remove, enable or disable it.
const romonAllPorts = "all"

// ResourceToolRomonPort https://help.mikrotik.com/docs/spaces/ROS/pages/8978569/RoMON
func ResourceToolRomonPort() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/tool/romon/port"),
		MetaId:           PropId(Id),

		KeyComment: PropCommentRw,
		"cost": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "Cost of the port, from `0` to `4294967295`. An entry for one interface has priority over " +
				"the entry for `all`.",
			ValidateFunc:     validation.IntAtLeast(0),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyDefault:  PropDefaultRo,
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"forbid": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Whether the interface is kept out of the RoMON network.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyInterface: {
			Type:     schema.TypeString,
			Required: true,
			Description: "Interface that takes part in the RoMON network, or an interface list. RouterOS has an entry " +
				"for `all` from the start: the resource takes it over and changes its `cost`, `forbid`, `secrets` and " +
				"`comment`. RouterOS does not let anyone disable or remove it, so destroying the resource leaves it on the router " +
				"as it is.",
		},
		"secrets": romonSecrets("Secrets that hash the RoMON messages on this port, in place of those of " +
			"`routeros_tool_romon`. " + romonSecretsDescription),
	}

	read := readAnew(resSchema, DefaultRead(resSchema), "secrets")
	create := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if d.Get(KeyInterface).(string) != romonAllPorts {
			return ResourceCreate(ctx, resSchema, d, m)
		}
		res, err := ReadItemsFiltered([]string{KeyInterface + "=" + romonAllPorts}, GetMetadata(resSchema).Path,
			m.(Client))
		if err != nil {
			return diag.FromErr(err)
		}
		if len(*res) != 1 {
			return diag.Errorf("RouterOS has %d entries of /tool/romon/port for all interfaces, want one", len(*res))
		}
		id := (*res)[0].GetID(Id)
		if diags := updateRomonAllPorts(resSchema, d, m.(Client), id); diags.HasError() {
			return diags
		}
		d.SetId(id)
		return nil
	}
	update := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if d.Get(KeyInterface).(string) != romonAllPorts {
			return ResourceUpdate(ctx, resSchema, d, m)
		}
		return updateRomonAllPorts(resSchema, d, m.(Client), d.Id())
	}

	return &schema.Resource{
		Description: "A port of the RoMON (Router Management Overlay Network) service. The service itself is " +
			"`routeros_tool_romon`.",

		CreateContext: thenRead(resSchema, create, read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, update, read),
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			if d.Get(KeyInterface).(string) != romonAllPorts {
				return ResourceDelete(ctx, resSchema, d, m)
			}
			return SystemResourceDelete(ctx, resSchema, d, m)
		},
		CustomizeDiff: romonAllPortsDiff,

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}

// updateRomonAllPorts changes the entry for all interfaces, without the
// arguments RouterOS does not let anyone change.
func updateRomonAllPorts(s map[string]*schema.Schema, d *schema.ResourceData, c Client, id string) diag.Diagnostics {
	item, metadata := TerraformResourceDataToMikrotik(s, d)
	delete(item, KeyInterface)
	delete(item, KeyDisabled)
	if len(item) == 0 {
		return nil
	}
	_, err := UpdateItem(&ItemId{Id, id}, metadata.Path, item, c)
	return diag.FromErr(err)
}

// romonAllPortsDiff refuses to disable the entry for all interfaces, and makes
// a change from or to it a new resource, as it is not an item of its own.
func romonAllPortsDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	o, n := d.GetChange(KeyInterface)
	// The configuration, not the state: a disabled port may become the entry for all.
	disabled := cty.NullVal(cty.Bool)
	if config := d.GetRawConfig(); config.IsKnown() && !config.IsNull() {
		disabled = config.GetAttr(KeyDisabled)
	}
	if n.(string) == romonAllPorts && disabled.IsKnown() && !disabled.IsNull() && disabled.True() {
		return fmt.Errorf("RouterOS cannot disable the RoMON port entry for all interfaces: use forbid = true")
	}
	if d.Id() != "" && o != n && (o.(string) == romonAllPorts || n.(string) == romonAllPorts) {
		return d.ForceNew(KeyInterface)
	}
	return nil
}
