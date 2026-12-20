package routeros

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
{
	"bridge":"bridge1",
	"peer-port":"stack-link"
}
*/

const bridgeMlagMoved = "RouterOS 7.22 moved the MLAG settings to the bridge: use the mlag_heartbeat, " +
	"mlag_peer_port and mlag_priority attributes of routeros_interface_bridge instead of routeros_bridge_mlag"

// routerOSVersionAtLeast reports whether the connected RouterOS is version
// min or newer (7.26rc2 counts as 7.26).
func routerOSVersionAtLeast(min string) (bool, error) {
	current, err := parseRouterOSVersion(regexp.MustCompile(`^\d+(\.\d+)*`).FindString(RouterOSVersion))
	if err != nil {
		return false, err
	}
	want, err := parseRouterOSVersion(min)
	if err != nil {
		return false, err
	}
	return current >= want, nil
}

// https://help.mikrotik.com/docs/display/ROS/Multi-chassis+Link+Aggregation+Group
func ResourceInterfaceBridgeMlag() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/bridge/mlag"),
		MetaId:           PropId(Id),

		"bridge": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "The bridge interface where MLAG is being created.",
		},
		"heartbeat": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "This setting controls how often heartbeat messages are sent to check the connection between peers. " +
				"If no heartbeat message is received for three intervals in a row, the peer logs a warning about " +
				"potential communication problems. If set to none, heartbeat messages are not sent at all.",
			DiffSuppressFunc: TimeEqual,
		},
		"peer_port": {
			Type:     schema.TypeString,
			Required: true,
			Description: "An interface that will be used as a peer port. Both peer devices are using inter-chassis " +
				"communication over these peer ports to establish MLAG and update the host table. Peer port should be " +
				"isolated on a different untagged VLAN using a pvid setting. Peer port can be configured as a bonding " +
				"interface.",
		},
		"priority": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "This setting changes the priority for selecting the primary MLAG node. A lower number means " +
				"higher priority. If both MLAG nodes have the same priority, the one with the lowest bridge MAC address " +
				"will become the primary device.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	// /interface/bridge/mlag no longer exists from RouterOS 7.22: creating or
	// changing the resource fails with a pointer to the bridge attributes,
	// reading keeps the state with a warning and deleting only forgets it,
	// so the resource can be removed from a configuration.
	moved := func() (bool, diag.Diagnostics) {
		atLeast, err := routerOSVersionAtLeast("7.22")
		if err != nil {
			return false, diag.FromErr(err)
		}
		return atLeast, nil
	}
	createLegacyMlag := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if gone, diags := moved(); diags != nil || gone {
			if gone {
				return diag.Errorf("%s", bridgeMlagMoved)
			}
			return diags
		}
		return DefaultSystemCreate(resSchema)(ctx, d, m)
	}
	updateLegacyMlag := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if gone, diags := moved(); diags != nil || gone {
			if gone {
				return diag.Errorf("%s", bridgeMlagMoved)
			}
			return diags
		}
		return DefaultSystemUpdate(resSchema)(ctx, d, m)
	}
	readLegacyMlag := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		gone, diags := moved()
		if diags != nil {
			return diags
		}
		if gone {
			return diag.Diagnostics{{
				Severity: diag.Warning,
				Summary:  "routeros_bridge_mlag does not work on RouterOS 7.22 and later",
				Detail:   bridgeMlagMoved + ", and remove routeros_bridge_mlag from the configuration.",
			}}
		}
		return DefaultSystemRead(resSchema)(ctx, d, m)
	}
	deleteLegacyMlag := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		gone, diags := moved()
		if diags != nil {
			return diags
		}
		if gone {
			d.SetId("")
			return nil
		}
		return DefaultSystemDelete(resSchema)(ctx, d, m)
	}

	return &schema.Resource{
		Description: "MLAG settings for RouterOS before 7.22. RouterOS 7.22 and later have them on the bridge: " +
			"use `mlag_heartbeat`, `mlag_peer_port` and `mlag_priority` of `routeros_interface_bridge`.",
		DeprecationMessage: bridgeMlagMoved + ".",
		CreateContext:      createLegacyMlag,
		ReadContext:        readLegacyMlag,
		UpdateContext:      updateLegacyMlag,
		DeleteContext:      deleteLegacyMlag,

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}
}
