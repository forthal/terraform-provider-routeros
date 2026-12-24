package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// writeWireguardPeerKeys changes what is sent of the keys of a peer.
func writeWireguardPeerKeys(item MikrotikItem, d *schema.ResourceData) {
	update := d.Id() != "" && !d.IsNewResource()
	// RouterOS drops the private key when it gets a public one alone, also the one it has (7.25.3).
	if update && !d.HasChange("public_key") && !d.HasChange("private_key") {
		delete(item, "public-key")
	}
}

// ResourceInterfaceWireguardPeer https://help.mikrotik.com/docs/display/ROS/WireGuard#WireGuard-Peers
func ResourceInterfaceWireguardPeer() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/wireguard/peers"),
		MetaId:           PropId(Id),

		"allowed_address": {
			Type:     schema.TypeList,
			Required: true,
			Description: "List of IP (v4 or v6) addresses with CIDR masks from which incoming traffic for this peer " +
				"is allowed and to which outgoing traffic for this peer is directed. The catch-all 0.0.0.0/0 may be " +
				"specified for matching all IPv4 addresses, and ::/0 may be specified for matching all IPv6 addresses.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
				// ValidateFunc: ValidationIpAddress,
			},
		},
		"client_address": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     ListElem(),
			Description: "Addresses of the WireGuard interface of the client that is set up from the generated " +
				"configuration (for example a phone that scans the QR code), in order.",
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual),
		},
		"client_allowed_address": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     ListElem(),
			Description: "IP (v4 or v6) prefixes that the client, when it is set up from the generated " +
				"configuration (for example a QR code), sends through the tunnel (`AllowedIPs` of the client).",
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual),
		},
		"client_dns": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     ListElem(),
			Description: "DNS servers of the client that is set up from the generated configuration, in order of " +
				"use. Specify when using WireGuard Server as a VPN gateway for peer traffic.",
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual),
		},
		"client_endpoint": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "The IP address and port number of the WireGuard Server.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"client_keepalive": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Same as persistent-keepalive but from peer side.",
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		},
		"client_listen_port": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "The local port upon which this WireGuard tunnel will listen for incoming traffic from peers, " +
				"and the port from which it will source outgoing packets. Left out, a port other than `0` stays " +
				"on the router; to remove it, leave it out here and run `/interface/wireguard/peers/unset [find name=peer1] " +
				"value-name=client-listen-port` on the router (RouterOS 7.25+; 7.24 keeps the port, only a new peer is " +
				"without one). With `0`, the generated configuration has the port 51820.",
			ValidateFunc:     Validation64k,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"client_mtu": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "MTU set on the client when it imports the configuration. RouterOS 7.25+.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"current_endpoint_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The most recent source IP address of correctly authenticated packets from the peer.",
		},
		"current_endpoint_port": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "The most recent source IP port of correctly authenticated packets from the peer.",
		},
		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"endpoint_address": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "An endpoint IP or hostname can be left blank to allow remote connection from any address.",
		},
		"endpoint_port": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			Description:  "An endpoint port can be left blank to allow remote connection from any port.",
			ValidateFunc: ValidationNumber(0, maxUint32),
		},
		KeyInterface: PropInterfaceRw,
		"is_responder": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Specifies if peer is intended to be connection initiator or only responder. Should be used on " +
				"WireGuard devices that are used as `servers` for other devices as clients to connect to. Otherwise " +
				"router will all repeatedly try to connect `endpoint-address` or `current-endpoint-address` causing " +
				"unnecessary system logs to be written.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"last_handshake": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Time in seconds after the last successful handshake.",
		},
		KeyName: PropNameOptional("Name of the tunnel."),
		"persistent_keepalive": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "A seconds interval, between 1 and 65535 inclusive (`0s` for none), of how often to send an authenticated " +
				"empty packet to the peer for the purpose of keeping a stateful firewall or NAT mapping valid " +
				"persistently. For example, if the interface very rarely sends traffic, but it might at anytime " +
				"receive traffic from a peer, and it is behind NAT, the interface might benefit from having a " +
				"persistent keepalive interval of 25 seconds.",
			DiffSuppressFunc: TimeEqual,
			ValidateFunc:     ValidationDurationBetween(0, 65535),
		},
		"preshared_key": {
			Type:      schema.TypeString,
			Optional:  true,
			Sensitive: true,
			Description: "A **base64** preshared key. Optional, and may be omitted. This option adds an additional layer " +
				"of symmetric-key cryptography to be mixed into the already existing public-key cryptography, for " +
				"post-quantum resistance.",
		},
		"private_key": {
			Type:             schema.TypeString,
			Optional:         true,
			Sensitive:        true,
			Description:      "A base64 private key. If not specified, it will be automatically generated upon interface creation.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"public_key": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "The remote peer's calculated public key.",
		},
		"rx": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The total amount of bytes received from the peer.",
		},
		"tx": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The total amount of bytes transmitted to the peer.",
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
	}, "client_address", "client_allowed_address", "client_dns")
}
