package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*1",
    "alternative-subnets": "",
    "disabled": "false",
    "inactive": "false",
    "interface": "ether2",
    "last-member-query-interval": "1s",
    "query-interval": "2m5s",
    "query-response-interval": "10s",
    "robustness": "2",
    "state.querier": "true",
    "state.query-interval": "2m5s",
    "state.robustness": "2",
    "state.rx-bytes": "0",
    "state.rx-packets": "0",
    "state.source-ip-address": "10.77.2.1",
    "state.tx-bytes": "0",
    "state.tx-packets": "0",
    "threshold": "1",
    "upstream": "false"
  }

RouterOS 7.24 reports querier, source-ip-address and the counters without the state. prefix, and has no
query settings. An inactive interface reports neither, and the upstream interface no query settings.
*/

// https://help.mikrotik.com/docs/spaces/ROS/pages/128221386/IGMP+Proxy
func ResourceRoutingIgmpProxyInterface() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/routing/igmp-proxy/interface"),
		MetaId:           PropId(Id),
		// Counters, and the query interval and robustness in use while the interface is the querier.
		MetaSkipFields: PropSkipFields("rx_bytes", "rx_packets", "tx_bytes", "tx_packets", "state.rx_bytes",
			"state.rx_packets", "state.tx_bytes", "state.tx_packets", "state.query_interval", "state.robustness"),

		"alternative_subnets": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "By default, only packets from directly attached subnets are accepted. This parameter can be " +
				"used to specify a list of alternative valid packet source subnets, both for data or IGMP packets. Has " +
				"an effect only on the upstream interface. Should be used when the source of multicast data often is " +
				"in a different IP network.",
		},
		KeyComment:   PropCommentRw,
		KeyDisabled:  PropDisabledRw,
		KeyInactive:  PropInactiveRo,
		KeyInterface: PropInterfaceRw,
		"last_member_query_interval": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "How long to wait for a report after a leave message before the group is removed. " +
				"Downstream interfaces only. RouterOS 7.25+.",
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		},
		"querier": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the router is the IGMP querier on this interface.",
		},
		"query_interval": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Interval between general queries the querier sends. Downstream interfaces only. " +
				"RouterOS 7.25+.",
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		},
		"query_response_interval": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Maximum time a host may take to answer a general query. Downstream interfaces only. " +
				"RouterOS 7.25+.",
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		},
		"robustness": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "IGMP robustness variable, 1 to 7: how many lost packets the querier tolerates (RFC 3376 " +
				"says it should not be 1). Downstream interfaces only. RouterOS 7.25+.",
			ValidateFunc:     validation.IntBetween(1, 7),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"source_ip_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Source address of the IGMP packets the router sends on this interface.",
		},
		"threshold": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Minimal TTL. Packets received with a lower TTL value are ignored.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"upstream": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "The interface is called `upstream` if it's in the direction of the root of the multicast " +
				"tree. An IGMP forwarding router must have exactly one upstream interface configured. The upstream interface " +
				"is used to send out IGMP membership requests.",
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
