package routeros

import (
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// ResourceDhcpServerLease https://wiki.mikrotik.com/wiki/Manual:IP/DHCP_Server
func ResourceDhcpServerLease() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/dhcp-server/lease"),
		MetaId:           PropId(Id),
		// RouterOS rejects an empty queue: removing it from the configuration unsets it.
		MetaSetUnsetFields: PropSetUnsetFields("parent_queue", "queue_type"),

		"active_agent_circuit_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Read-only `active-agent-circuit-id` value RouterOS reports.",
		},
		"active_agent_circuit_id_ascii": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "`active_agent_circuit_id` as text.",
		},
		"active_agent_remote_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Read-only `active-agent-remote-id` value RouterOS reports.",
		},
		"active_agent_remote_id_ascii": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "`active_agent_remote_id` as text.",
		},
		"active_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The IP address of the machine currently holding the DHCP lease.",
		},
		"active_client_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Actual client-id of the client.",
		},
		"active_hostname": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The hostname of the machine currently holding the DHCP lease.",
		},
		"active_mac_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The MAC address of of the machine currently holding the DHCP lease.",
		},
		"address": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "The IP address of the DHCP lease to be created.",
		},
		"address_lists": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        ListElem(),
			Description: "Address lists to which the address is added while the lease is bound.",
		},
		"active_server": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Actual dhcp server, which serves this client.",
		},
		"age": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Time since the lease was created.",
		},
		"agent_circuit_id": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "When set, the lease matches requests whose relay agent information (option 82) has this " +
				"circuit ID, in hexadecimal (`0x` is optional). RouterOS reports it without `0x`. Set `\"\"` to clear " +
				"it; leaving the attribute out does not change it on the router.",
			ValidateFunc:     validation.StringMatch(dhcpAgentIdRegexp, "value must be hexadecimal, for example 0x0a1b"),
			DiffSuppressFunc: dhcpAgentIdEqual,
		},
		"agent_remote_id": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "When set, the lease matches requests whose relay agent information (option 82) has this " +
				"remote ID, in hexadecimal (`0x` is optional). RouterOS reports it without `0x`. Set `\"\"` to clear " +
				"it; leaving the attribute out does not change it on the router.",
			ValidateFunc:     validation.StringMatch(dhcpAgentIdRegexp, "value must be hexadecimal, for example 0x0a1b"),
			DiffSuppressFunc: dhcpAgentIdEqual,
		},
		"allow_dual_stack_queue": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Creates a single simple queue entry for both IPv4 and IPv6 addresses, uses the MAC address " +
				"and DUID for identification.",
		},
		"always_broadcast": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Send all replies as broadcasts.",
		},
		"class_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Class ID of the client. This option is available in RouterOS starting from version 7.16.",
		},
		"block_access": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "Whether to block access for this DHCP client (true|false).",
		},
		"blocked": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the lease is blocked.",
		},
		// bridge_port ?
		"client_id": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "If specified, must match DHCP 'client identifier' option of the request.",
		},
		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		"dhcp_option": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        ListElem(),
			Description: "Add additional DHCP options.",
		},
		"dhcp_option_set": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Add additional set of DHCP options.",
		},
		"dynamic": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the dhcp lease is static or dynamic. Dynamic leases are not guaranteed to continue to be assigned to that specific device.",
		},
		"expires_after": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Time until lease expires.",
		},
		"host_name": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The hostname of the device",
		},
		"insert_queue_before": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Specify where to place dynamic simple queue entries for static DCHP leases with " +
				"rate-limit parameter set.",
		},
		"last_seen": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"lease_time": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Time that the client may use the address. If set to 0s lease will never expire.",
			DiffSuppressFunc: TimeEqual,
		},
		"mac_address": {
			Type:             schema.TypeString,
			Required:         true,
			Description:      "The MAC addreess of the DHCP lease to be created.",
			ValidateFunc:     validation.IsMACAddress,
			DiffSuppressFunc: MacAddressEqual,
		},
		"parent_queue": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Parent queue of the dynamic simple queue that `rate_limit` creates. Set `\"\"` to unset " +
				"it; leaving the attribute out does not change it on the router.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"queue_type": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Queue type of the dynamic simple queue that `rate_limit` creates. Set `\"\"` to unset " +
				"it; leaving the attribute out does not change it on the router.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"radius": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Shows if this dynamic lease is authenticated by RADIUS or not.",
		},
		"rate_limit": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Adds a dynamic simple queue to limit IP's bandwidth to a specified rate. " +
				"Requires the lease to be static.",
		},
		"reconfigure_key": {
			Type:      schema.TypeString,
			Computed:  true,
			Sensitive: true,
			Description: "Key the server gave the client for authenticating DHCP reconfigure messages (RFC 6704); " +
				"needs `use_reconfigure` on the server.",
		},
		"reconfigure_last_sent": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Replay-detection counter of the last DHCP reconfigure message sent to the client.",
		},
		"reconfigure_status": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Read-only `reconfigure-status` value RouterOS reports.",
		},
		"routes": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     ListElem(),
			Description: "Routes the server adds while the lease is bound, as `dst-address gateway [distance]`, " +
				"for example `10.0.0.0/24 192.168.88.1 1`. Set `[]` to clear them; leaving the attribute " +
				"out does not change them on the router.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"server": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Server name which serves this client.",
		},
		"status": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Lease status.",
		},
		"src_mac_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Source MAC address.",
		},
		"use_src_mac": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "When this option is set server uses source MAC address instead of received CHADDR to " +
				"assign address.",
		},
	}
	return upgradeStringsToLists(&schema.Resource{
		Description: "Creates a DHCP lease on the mikrotik device.",

		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}, "address_lists", "dhcp_option", "routes")
}

var dhcpAgentIdRegexp = regexp.MustCompile(`^$|^(0[xX])?[0-9a-fA-F]+$`)

// dhcpAgentIdEqual compares relay agent IDs as RouterOS does: hexadecimal, with or without 0x, in any case.
// An ID left out of the configuration is not compared (ADR-0003, rule 8).
func dhcpAgentIdEqual(k, old, new string, d *schema.ResourceData) bool {
	if AlwaysPresentNotUserProvided(k, old, new, d) {
		return true
	}
	norm := func(s string) string {
		s = strings.ToUpper(s)
		return strings.TrimPrefix(s, "0X")
	}
	return norm(old) == norm(new)
}
