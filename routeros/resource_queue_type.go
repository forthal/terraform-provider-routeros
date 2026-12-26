package routeros

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*FFFFFFFA",
    "default": "true",
    "kind": "pcq",
    "name": "pcq-upload-default",
    "pcq-burst-rate": "0",
    "pcq-burst-threshold": "0",
    "pcq-burst-time": "10s",
    "pcq-classifier": "src-address",
    "pcq-dst-address-mask": "32",
    "pcq-dst-address6-mask": "128",
    "pcq-limit": "50",
    "pcq-rate": "0",
    "pcq-src-address-mask": "32",
    "pcq-src-address6-mask": "128",
    "pcq-total-limit": "2000"
  },
*/

// https://help.mikrotik.com/docs/spaces/ROS/pages/328088/Queues#Queues-QueueTypes
// https://wiki.mikrotik.com/Manual:Queue#Queue_Types
// bareTimeNote ends the description of the times of CoDel, FQ-CoDel and CAKE,
// which are milliseconds in practice: RouterOS reads 100 as 1m40s.
const bareTimeNote = " A number without a unit is seconds: `100` is 100 seconds; write 100 milliseconds as `100ms`."

func ResourceQueueType() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/queue/type"),
		MetaId:           PropId(Id),

		KeyDefault: PropDefaultRo,
		"kind": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Queue kind.",
		},
		KeyName: PropName("Type name."),
		// BFIFO
		"bfifo_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Maximum number of bytes that the BFIFO queue can hold. Applies if `kind` is `bfifo`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		// MQ PFIFO
		"mq_pfifo_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Multi-queue PFIFO limit.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		// PFIFO
		"pfifo_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Maximum number of packets that the PFIFO queue can hold. Applies if `kind` is `pfifo`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		// RED
		"red_avg_packet": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Used by RED for average queue size calculations (for packet to byte translation).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"red_burst": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Number of packets allowed for bursts of packets when there are no packets in the queue.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"red_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "RED queue limit in packets.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"red_max_threshold": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "The average queue size at which packet marking probability is the highest.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"red_min_threshold": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Average queue size in bytes.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		// SFQ
		"sfq_allot": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Amount of data in bytes that can be sent in one round-robin round.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"sfq_perturb": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "How often hash function must be refreshed.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		// PCQ
		"pcq_burst_rate": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Maximal upload/download data rate which can be reached while the burst for substream is allowed.",
			DiffSuppressFunc: BitsEqual,
		},
		"pcq_burst_threshold": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "This is value of burst on/off switch.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"pcq_burst_time": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Period of time, in seconds, over which the average data rate is calculated. (This is " +
				"NOT the time of actual burst).",
			DiffSuppressFunc: TimeEqual,
		},
		"pcq_classifier": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "Selection of sub-stream identifiers.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.StringInSlice([]string{"src-address", "dst-address", "src-port", "dst-port"}, false),
			},
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"pcq_dst_address_mask": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Size of IPv4 network that will be used as dst-address sub-stream identifier. A number " +
				"from 0 to 32 or a netmask (`255.255.255.0`).",
			ValidateFunc:     validateNetmask,
			DiffSuppressFunc: NotUserProvidedOr(netmaskEqual),
		},
		"pcq_dst_address6_mask": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Size of IPV6 network that will be used as dst-address sub-stream identifier.",
			ValidateFunc:     validation.IntBetween(0, 128),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"pcq_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Queue size of a single sub-stream (in kilobytes).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"pcq_rate": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Maximal available data rate of each sub-steam.",
			DiffSuppressFunc: BitsEqual,
		},
		"pcq_src_address_mask": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Size of IPv4 network that will be used as src-address sub-stream identifier. A number " +
				"from 0 to 32 or a netmask (`255.255.255.0`).",
			ValidateFunc:     validateNetmask,
			DiffSuppressFunc: NotUserProvidedOr(netmaskEqual),
		},
		"pcq_src_address6_mask": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Size of IPV6 network that will be used as src-address sub-stream identifier.",
			ValidateFunc:     validation.IntBetween(0, 128),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"pcq_total_limit": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "Max amount of bytes queued (in kilobytes) for all sub-streams per PCQ instance. " +
				"Note that each queue tree entry has its own PCQ instance.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		// CoDel
		"codel_ce_threshold": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Marks packets above a configured threshold with ECN." +
				bareTimeNote,
			ValidateFunc:     validateTimeSet,
			DiffSuppressFunc: TimeEqual,
		},
		"codel_ecn": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "An option is used to mark packets instead of dropping them.",
		},
		"codel_interval": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Interval should be set on the order of the worst-case RTT through the bottleneck giving " +
				"endpoints sufficient time to react." +
				bareTimeNote,
			DiffSuppressFunc: TimeEqual,
		},
		"codel_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Queue limit, when the limit is reached, incoming packets are dropped.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"codel_target": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Represents an acceptable minimum persistent queue delay." +
				bareTimeNote,
			DiffSuppressFunc: TimeEqual,
		},
		// FQ-Codel
		"fq_codel_ce_threshold": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Marks packets above a configured threshold with ECN." +
				bareTimeNote,
			ValidateFunc:     validateTimeSet,
			DiffSuppressFunc: TimeEqual,
		},
		"fq_codel_ecn": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "An option is used to mark packets instead of dropping them. RouterOS turns it on for a new queue type.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"fq_codel_flows": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "A number of flows into which the incoming packets are classified.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"fq_codel_interval": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Interval should be set on the order of the worst-case RTT through the bottleneck giving " +
				"endpoints sufficient time to react." +
				bareTimeNote,
			DiffSuppressFunc: TimeEqual,
		},
		"fq_codel_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Queue limit, when the limit is reached, incoming packets are dropped.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"fq_codel_memlimit": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "A total number of bytes that can be queued in this FQ-CoDel instance. Will be enforced " +
				"from the fq-codel-limit parameter.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"fq_codel_quantum": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "A number of bytes used as 'deficit' in the fair queuing algorithm. Default (1514 bytes) " +
				"corresponds to the Ethernet MTU plus the hardware header length of 14 bytes.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"fq_codel_target": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Represents an acceptable minimum persistent queue delay." +
				bareTimeNote,
			DiffSuppressFunc: TimeEqual,
		},
		// CAKE
		"cake_ack_filter": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"cake_atm": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true, // queueTypePlan
			Description: "Compensates for ATM cell framing, which is normally found on ADSL links. " +
				"`cake_overhead_scheme` sets it, and wins over it.",
			DiffSuppressFunc: leftOutOrUnset("none"),
		},
		"cake_autorate_ingress": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Automatic capacity estimation based on traffic arriving at this qdisc. This is most likely " +
				"to be useful with cellular links, which tend to change quality randomly.  The Bandwidth Limit " +
				"parameter can be used in conjunction to specify an initial estimate. The shaper will periodically be " +
				"set to a bandwidth slightly below the estimated rate.  This estimator cannot estimate the bandwidth " +
				"of links downstream of itself.",
		},
		"cake_bandwidth": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Sets the shaper bandwidth.",
			DiffSuppressFunc: BitsEqual,
		},
		"cake_diffserv": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "CAKE can divide traffic into `tins` based on the Diffserv field:" +
				"\n  * `diffserv4` Provides a general-purpose Diffserv implementation with four tins: Bulk (CS1), " +
				"6.25% threshold, generally low priority. Best Effort (general), 100% threshold. Video (AF4x, AF3x, " +
				"CS3, AF2x, CS2, TOS4, TOS1), 50% threshold. Voice (CS7, CS6, EF, VA, CS5, CS4), 25% threshold." +
				"\n  * `diffserv3` (default) Provides a simple, general-purpose Diffserv implementation with three " +
				"tins: Bulk (CS1), 6.25% threshold, generally low priority. Best Effort (general), 100% threshold. " +
				"Voice (CS7, CS6, EF, VA, TOS4), 25% threshold, reduced Codel interval.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"cake_flowmode": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "\n  * `flowblind` - Disables flow isolation; all traffic passes through a single queue for each tin." +
				"\n  * `srchost` - Flows are defined only by source address." +
				"\n  * `dsthost` Flows are defined only by destination address." +
				"\n  * `hosts` - Flows are defined by source-destination host pairs. This is host isolation, rather " +
				"than flow isolation." +
				"\n  * `flows` - Flows are defined by the entire 5-tuple of source address, a destination address, " +
				"transport protocol, source port, and destination port. This is the type of flow isolation performed " +
				"by SFQ and fq_codel." +
				"\n  * `dual-srchost` Flows are defined by the 5-tuple, and fairness is applied first over source " +
				"addresses, then over individual flows. Good for use on egress traffic from a LAN to the internet, " +
				"where it'll prevent any LAN host from monopolizing the uplink, regardless of the number of flows they use." +
				"\n  * `dual-dsthost` Flows are defined by the 5-tuple, and fairness is applied first over destination " +
				"addresses, then over individual flows. Good for use on ingress traffic to a LAN from the internet, " +
				"where it'll prevent any LAN host from monopolizing the downlink, regardless of the number of flows they use." +
				"\n  * `triple-isolate` - Flows are defined by the 5-tuple, and fairness is applied over source *and* " +
				"destination addresses intelligently (ie. not merely by host-pairs), and also over individual flows." +
				"\n  * `nat` Instructs Cake to perform a NAT lookup before applying flow- isolation rules, to determine " +
				"the true addresses and port numbers of the packet, to improve fairness between hosts `inside` the NAT. " +
				"This has no practical effect in `flowblind` or `flows` modes, or if NAT is performed on a different host." +
				"\n  * `nonat` (default) The cake will not perform a NAT lookup. Flow isolation will be performed using " +
				"the addresses and port numbers directly visible to the interface Cake is attached to.",
			ValidateFunc: validation.StringInSlice([]string{"dsthost", "dual-dsthost", "dual-srchost", "flowblind",
				"flows", "hosts", "srchost", "triple-isolate"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"cake_memlimit": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "Limit the memory consumed by Cake to LIMIT bytes. By default, the limit is calculated based " +
				"on the bandwidth and RTT settings.",
		},
		"cake_mpu": {
			Type:     schema.TypeInt,
			Optional: true,
			Computed: true, // queueTypePlan
			Description: "Rounds each packet (including overhead) up to a minimum length BYTES. `cake_overhead_scheme` " +
				"may set it, and wins over it.",
			ValidateFunc:     validation.IntBetween(-64, 256),
			DiffSuppressFunc: leftOutOrUnset("0"),
		},
		"cake_nat": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Instructs Cake to perform a NAT lookup before applying a flow-isolation rule.",
		},
		"cake_overhead": {
			Type:             schema.TypeInt,
			Optional:         true,
			Computed:         true, // queueTypePlan
			Description:      "Adds BYTES to the size of each packet. BYTES may be negative.",
			ValidateFunc:     validation.IntBetween(-64, 256),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"cake_overhead_scheme": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Sets `cake_atm`, `cake_mpu` and `cake_overhead` for a kind of link: `bridged-llcsnap`, `bridged-ptm`, " +
				"`bridged-vcmux`, `conservative` (`convervative` in RouterOS 7.24, which has the word with this misspelling), " +
				"`docsis`, `ether-vlan`, `ethernet`, `ipoa-llcsnap`, `ipoa-vcmux`, `pppoa-llc`, `pppoa-vcmux`, `pppoe-llcsnap`, " +
				"`pppoe-ptm`, `pppoe-vcmux`, `raw` or `via-ethernet`. `\"\"` is the same as leaving it out: no scheme.",
			// RouterOS has no word for no scheme: a variable of a module can only be empty.
			ValidateFunc: validation.StringInSlice([]string{"", "bridged-llcsnap", "bridged-ptm", "bridged-vcmux", "conservative",
				"convervative", "docsis", "ether-vlan", "ethernet", "ipoa-llcsnap", "ipoa-vcmux", "pppoa-llc", "pppoa-vcmux",
				"pppoe-llcsnap", "pppoe-ptm", "pppoe-vcmux", "raw", "via-ethernet"}, false),
		},
		"cake_rtt": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true, // queueTypePlan
			Description: "Manually specify an RTT. Default 100ms is suitable for most Internet traffic. " +
				"`cake_rtt_scheme` sets it, and wins over it." +
				bareTimeNote,
			DiffSuppressFunc: TimeEqual,
		},
		"cake_rtt_scheme": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "\n  * `datacentre` - For extremely high-performance 10GigE+ networks only. Equivalent to `RTT 100us`." +
				"\n  * `lan` - For pure Ethernet (not Wi-Fi) networks, at home or in the office. Don't use this when " +
				"shaping for an Internet access link. Equivalent to `RTT 1ms`." +
				"\n  * `metro` - For traffic mostly within a single city. Equivalent to `RTT 10ms`. regional For traffic " +
				"mostly within a European-sized country. Equivalent to `RTT 30ms`." +
				"\n  * `internet` (default) This is suitable for most Internet traffic. Equivalent to `RTT 100ms`." +
				"\n  * `oceanic` - For Internet traffic with generally above-average latency, such as that suffered by " +
				"Australasian residents. Equivalent to `RTT 300ms`." +
				"\n  * `satellite` - For traffic via geostationary satellites. Equivalent to `RTT 1000ms`." +
				"\n  * `interplanetary` - So named because Jupiter is about 1 light-hour from Earth. Use this to (almost) " +
				"completely disable AQM actions. Equivalent to `RTT 3600s`.",
			ValidateFunc: validation.StringInSlice([]string{"datacentre", "internet", "interplanetary", "lan", "metro",
				"none", "oceanic", "regional", "satellite"}, false),
			DiffSuppressFunc: cakeRttSchemeEqual,
		},
		"cake_wash": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Apply the wash option to clear all extra DiffServ (but not ECN bits), after priority queuing " +
				"has taken place.",
		},
	}

	return upgradeNumbersToStrings(&schema.Resource{
		Description: "RouterOS deletes a queue type that an interface still uses, and the interface then points to a type that " +
			"does not exist: give the interface another queue (`routeros_queue_interface`) and apply that before you remove the type.",
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   queueTypeRead(resSchema),
		UpdateContext: queueTypeUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		CustomizeDiff: queueTypePlan,

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}, "codel_ce_threshold", "fq_codel_ce_threshold", "pcq_dst_address_mask", "pcq_src_address_mask")
}

// queueTypePlan marks the values that another scheme or kind sets as not known
// yet. A resource that uses one of them would get another value in the apply than
// in its plan otherwise, which Terraform refuses.
func queueTypePlan(ctx context.Context, d *schema.ResourceDiff, m interface{}) error {
	config := d.GetRawConfig()
	if d.Id() == "" || config.IsNull() {
		return nil
	}
	changes := func(scheme string) bool {
		// One that is not known yet may turn out to be another one (HasChange is true for such a kind).
		if d.HasChange("kind") || !d.NewValueKnown(scheme) {
			return true
		}
		_, v := d.GetChange(scheme)
		return d.HasChange(scheme) && v.(string) != "" && v.(string) != "none"
	}
	for scheme, names := range map[string][]string{
		"cake_overhead_scheme": {"cake_atm", "cake_mpu", "cake_overhead"},
		"cake_rtt_scheme":      {"cake_rtt"},
	} {
		if !changes(scheme) {
			continue
		}
		for _, name := range names {
			if isLeftOut(config.GetAttr(name)) {
				if err := d.SetNewComputed(name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// cakeNone are the attributes RouterOS does not report when they are none. It
// takes no empty value for them.
var cakeNone = []string{"cake_atm", "cake_rtt_scheme"}

// queueTypeRead reads a queue type. RouterOS leaves these out when they have no
// value, for example after another cake_overhead_scheme. One that is none in the
// state stays none.
func queueTypeRead(s map[string]*schema.Schema) schema.ReadContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if d.Get("kind").(string) != "cake" {
			return readAnew(s, DefaultRead(s))(ctx, d, m)
		}
		var none []string
		for _, name := range cakeNone {
			if d.Get(name).(string) == "none" {
				none = append(none, name)
			}
		}
		diags := readAnew(s, DefaultRead(s), append([]string{"cake_mpu"}, cakeNone...)...)(ctx, d, m)
		if d.Id() == "" {
			return diags
		}
		for _, name := range none {
			if d.Get(name).(string) == "" {
				if err := d.Set(name, "none"); err != nil {
					diags = append(diags, diag.FromErr(err)...)
				}
			}
		}
		return diags
	}
}

// queueTypeUpdate sends only what the configuration has or the plan changes. The
// other attributes are in the state with the values of the router, which another
// scheme or kind changes: they are read again and not sent back.
func queueTypeUpdate(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		leftOut := unchangedLeftOut(s, d)
		// Sent as none, and empty in the state as planned: a scheme that is removed, and none in the
		// configuration of an item that was imported (leftOutOrUnset).
		var empty []string
		for _, name := range cakeNone {
			if d.Get(name).(string) == "" && !slices.Contains(leftOut, name) {
				empty = append(empty, name)
			}
		}
		// RouterOS keeps the scheme of a queue type that was cake before, does not show it, and ignores
		// cake_rtt as long as it is there.
		if config := d.GetRawConfig(); d.HasChange("kind") && d.Get("kind").(string) == "cake" &&
			d.Get("cake_rtt_scheme").(string) == "" && !config.IsNull() && !isLeftOut(config.GetAttr("cake_rtt")) {
			if i := slices.Index(leftOut, "cake_rtt_scheme"); i >= 0 {
				leftOut = slices.Delete(leftOut, i, i+1)
				empty = append(empty, "cake_rtt_scheme")
			}
		}
		set := func(value string) (diags diag.Diagnostics) {
			for _, name := range empty {
				if err := d.Set(name, value); err != nil {
					diags = append(diags, diag.FromErr(err)...)
				}
			}
			return diags
		}
		if diags := set("none"); diags.HasError() {
			return diags
		}
		sent := schemaWithSkipFields(s, leftOut...)
		// The same for the scheme of the overhead. An empty value removes it, and it is removed even if
		// the configuration has none of its values: it is not computed, so the next plan would remove it.
		if i := slices.Index(leftOut, "cake_overhead_scheme"); i >= 0 && d.HasChange("kind") && d.Get("kind").(string) == "cake" {
			sent = schemaWithSkipFields(s, slices.Delete(slices.Clone(leftOut), i, i+1)...)
			scheme := *s["cake_overhead_scheme"]
			scheme.Optional = false // an empty optional one is not sent
			sent["cake_overhead_scheme"] = &scheme
		}
		if diags := ResourceUpdate(ctx, sent, d, m); diags.HasError() {
			d.Partial(true) // the state must not have the values that were not written
			return diags
		}
		if diags := set(""); diags.HasError() {
			return diags
		}
		// queueTypeRead has its own rule for these: one that was none stays none.
		if d.Get("kind").(string) == "cake" {
			leftOut = slices.DeleteFunc(leftOut, func(name string) bool { return slices.Contains(cakeNone, name) })
		}
		return readAnew(s, queueTypeRead(s), leftOut...)(ctx, d, m)
	}
}

// leftOutOrUnset is a DiffSuppressFunc for an attribute that keeps the value of
// the router when it is left out, and that RouterOS does not show when it has
// the value unset.
func leftOutOrUnset(unset string) schema.SchemaDiffSuppressFunc {
	return func(k, old, new string, d *schema.ResourceData) bool {
		return AlwaysPresentNotUserProvided(k, old, new, d) ||
			d.Id() != "" && (old == "" || old == unset) && new == unset
	}
}

// cakeRttSchemeEqual shows the removal of a scheme when the configuration has
// cake_rtt: RouterOS ignores cake-rtt as long as there is a scheme.
func cakeRttSchemeEqual(k, old, new string, d *schema.ResourceData) bool {
	if config := d.GetRawConfig(); new == "" && old != "none" && !config.IsNull() && !isLeftOut(config.GetAttr("cake_rtt")) {
		return false
	}
	return leftOutOrUnset("none")(k, old, new, d)
}
