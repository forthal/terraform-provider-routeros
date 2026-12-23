package routeros

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*13",
    "allow-fast-path": "false",
    "circuit-id": "",
    "connect-to": "192.0.2.3",
    "cookie-length": "0",
    "digest-hash": "md5",
    "disabled": "true",
    "ipsec-secret": "",
    "l2tp-proto-version": "l2tpv3-udp",
    "mac-address": "FE:16:86:0F:1F:F1",
    "mtu": "auto",
    "name": "l2tp-ether1",
    "running": "false",
    "unmanaged": "false",
    "use-ipsec": "false",
    "use-l2-specific-sublayer": "false"
  }
*/

// ResourceInterfaceL2tpEther https://help.mikrotik.com/docs/spaces/ROS/pages/2031631/L2TP
func ResourceInterfaceL2tpEther() *schema.Resource {
	boolRw := func(description string) *schema.Schema {
		return &schema.Schema{
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      description,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		}
	}
	keywordRw := func(description string, keywords ...string) *schema.Schema {
		return &schema.Schema{
			Type:             schema.TypeString,
			Optional:         true,
			Description:      description,
			ValidateFunc:     validation.StringInSlice(keywords, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		}
	}
	// The static values of a tunnel without the control protocol.
	unmanaged := func(description string) string {
		return description + " Only with `unmanaged_mode`."
	}
	idRw := func(description string) *schema.Schema {
		return &schema.Schema{
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      unmanaged(description),
			ValidateFunc:     Validation64k,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		}
	}
	cookieRw := func(description string) *schema.Schema {
		return &schema.Schema{
			Type:      schema.TypeString,
			Optional:  true,
			Sensitive: true,
			Description: unmanaged(description + " 8 or 16 hexadecimal digits, or an empty string for no " +
				"cookie."),
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^([[:xdigit:]]{8}|[[:xdigit:]]{16})?$`),
				"expected 8 or 16 hexadecimal digits, or an empty string"),
			DiffSuppressFunc: NotUserProvidedOr(func(_, old, new string, _ *schema.ResourceData) bool {
				return strings.EqualFold(old, new)
			}),
		}
	}

	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/l2tp-ether"),
		MetaId:           PropId(Id),

		KeyActualMtu: PropActualMtuRo,
		KeyAllowFastPath: boolRw("Whether to allow FastPath processing. RouterOS refuses it together with " +
			"`use_ipsec`."),
		"circuit_id": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Identifier of the remote end (virtual circuit ID). RouterOS asks for one together with " +
				"`local_address`, and for incoming connections (`connect_to` left out or `0.0.0.0`).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyComment: PropCommentRw,
		"connect_to": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Address or DNS name of the remote end, with a VRF (`192.0.2.1@vrf1`) where needed. " +
				"`0.0.0.0` waits for incoming connections. A change from an address to a DNS name or back, or from a " +
				"name to `0.0.0.0`, replaces the interface: RouterOS keeps the old address or name otherwise. Where " +
				"the new value is known only during the apply, such a change fails with an inconsistent plan; the next " +
				"apply makes it. Removing it from the configuration does not change it on the router.",
			ValidateFunc:     validateL2tpEtherConnectTo,
			DiffSuppressFunc: NotUserProvidedOr(l2tpEtherConnectToEqual),
		},
		"cookie_length": keywordRw("Length of the cookie: `0`, `4-bytes` or `8-bytes`. Outgoing connections only.",
			"0", "4-bytes", "8-bytes"),
		"digest_hash": keywordRw("Hash of the control messages: `md5`, `sha1` or `none`. Outgoing connections only.",
			"none", "md5", "sha1"),
		KeyDisabled: {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Whether the interface is disabled. RouterOS adds a new interface disabled when it is left " +
				"out.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyDynamic: PropDynamicRo,
		KeyIpsecSecret: {
			Type:      schema.TypeString,
			Optional:  true,
			Sensitive: true,
			Description: "Pre-shared key of `use_ipsec`. Outgoing connections only. RouterOS hides it from a user " +
				"without the policy `sensitive`: a change made on the router is then not detected. Leaving the " +
				"attribute out does not change it on the router.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"l2tp_proto_version": keywordRw("Encapsulation: `l2tpv3-ip` or `l2tpv3-udp`.", "l2tpv3-ip", "l2tpv3-udp"),
		KeyLocalAddress: {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      unmanaged("IPv4 or IPv6 address of the router to send the tunnel packets from."),
			ValidateFunc:     validation.IsIPAddress,
			DiffSuppressFunc: NotUserProvidedOr(ipAddressEqual),
		},
		"local_session_id":  idRw("Session ID on this router."),
		"local_tunnel_id":   idRw("Tunnel ID on this router."),
		KeyMacAddress:       PropMacAddressRw("MAC address of the interface. RouterOS picks one when it is left out.", false),
		KeyMtu:              PropMtuRw(),
		KeyName:             PropName("Name of the interface."),
		"peer_cookie":       cookieRw("Cookie of the received packets."),
		"remote_session_id": idRw("Session ID on the remote end."),
		"remote_tunnel_id":  idRw("Tunnel ID on the remote end."),
		KeyRunning:          PropRunningRo,
		"send_cookie":       cookieRw("Cookie of the sent packets."),
		"unmanaged": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the tunnel runs without the control protocol.",
		},
		"unmanaged_mode": boolRw("Whether the tunnel has static IDs and cookies on both ends, without the control " +
			"protocol."),
		"use_ipsec": boolRw("Whether to protect the tunnel with IPsec. RouterOS refuses it together with " +
			"`allow_fast_path`. Outgoing connections only."),
		"use_l2_specific_sublayer": boolRw("Whether the packets carry the default L2-specific sublayer of L2TPv3."),
	}

	// RouterOS reports unmanaged-mode only while it is on.
	read := readAnew(resSchema, DefaultRead(resSchema), "unmanaged_mode", KeyIpsecSecret)

	return &schema.Resource{
		Description: "An L2TPv3 Ethernet pseudowire (`/interface/l2tp-ether`).",

		CreateContext: thenRead(resSchema, DefaultCreate(resSchema), read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, DefaultUpdate(resSchema), read),
		DeleteContext: deleteStatic(resSchema),
		CustomizeDiff: l2tpEtherConnectToDiff,

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}

// validateL2tpEtherConnectTo is validateTunnelRemoteAddress without an
// interface behind the address, which RouterOS refuses here.
func validateL2tpEtherConnectTo(i interface{}, k string) ([]string, []error) {
	if strings.Contains(i.(string), "%") {
		return nil, []error{fmt.Errorf("%s: RouterOS takes no interface behind the address, got %q", k, i)}
	}
	return validateTunnelRemoteAddress(i, k)
}

// l2tpEtherConnectToEqual: RouterOS writes "::" as 0.0.0.0.
func l2tpEtherConnectToEqual(k, old, new string, d *schema.ResourceData) bool {
	if address, vrf := cutVrf(new); l2tpEtherAnyRemote(address) {
		new = "0.0.0.0@" + vrf
	}
	return tunnelRemoteAddressEqual(k, old, strings.TrimSuffix(new, "@"), d)
}

func l2tpEtherAnyRemote(s string) bool {
	address, _ := cutVrf(s)
	a, err := netip.ParseAddr(address)
	return err == nil && a.IsUnspecified()
}

// l2tpEtherConnectToDiff replaces the interface where RouterOS does not take
// another connect-to in place. It has an address and a name, and uses the name
// only while the address is 0.0.0.0 (measured on 7.25.3): a name does not
// remove the address, an address hides the name, and 0.0.0.0 brings a hidden
// name back.
func l2tpEtherConnectToDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() == "" || !d.HasChange("connect_to") || !d.NewValueKnown("connect_to") {
		return nil
	}
	isAddress := func(s string) bool {
		address, _ := cutVrf(s)
		_, err := netip.ParseAddr(address)
		return err == nil
	}
	o, n := d.GetChange("connect_to")
	from, to := o.(string), n.(string)
	if from != "" && !l2tpEtherAnyRemote(from) && isAddress(from) != isAddress(to) {
		return d.ForceNew("connect_to")
	}
	return nil
}
