package routeros

import (
	"fmt"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*12",
    "actual-mtu": "1460",
    "clamp-tcp-mss": "true",
    "disabled": "false",
    "dont-fragment": "no",
    "dscp": "inherit",
    "keepalive": "10s,10",
    "local-address": "2001:db8::2",
    "mtu": "auto",
    "name": "ipipv6-tunnel1",
    "remote-address": "2001:db8::1",
    "running": "false"
  }
*/

// ResourceInterfaceIpipv6 https://help.mikrotik.com/docs/spaces/ROS/pages/47579173/IPIP
func ResourceInterfaceIpipv6() *schema.Resource {
	keepalive := *PropKeepaliveRw
	keepalive.ValidateFunc = validation.Any(validation.StringIsEmpty, PropKeepaliveRw.ValidateFunc)
	keepalive.Description = "Interval and number of the keepalive probes (`10s,10`): the interface is no longer " +
		"running after that many probes without an answer. Without a number (`10s`) the one on the router stays, `10` " +
		"on a new interface. An empty string turns them off, for a peer that does not " +
		"answer them, such as a Linux tunnel."

	resSchema := map[string]*schema.Schema{
		MetaResourcePath:   PropResourcePath("/interface/ipipv6"),
		MetaId:             PropId(Id),
		MetaSetUnsetFields: PropSetUnsetFields("keepalive"),

		KeyActualMtu:   PropActualMtuRo,
		KeyClampTcpMss: PropClampTcpMssRw,
		KeyComment:     PropCommentRw,
		"current_remote_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Address of the remote end in use, such as the one the name in `remote_address` stands for.",
		},
		KeyDisabled:     PropDisabledRw,
		KeyDontFragment: PropDontFragmentRw,
		KeyDscp: {
			Type:     schema.TypeString,
			Optional: true,
			Description: "DSCP value of the tunnel packets: a number from `0` to `63`, or `inherit` for the value of " +
				"the packet inside.",
			ValidateDiagFunc: PropDscpRw.ValidateDiagFunc,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyIpsecSecret: {
			Type:      schema.TypeString,
			Optional:  true,
			Sensitive: true,
			Description: "When secret is specified, router adds dynamic IPsec peer to remote-address with pre-shared key " +
				"and policy (by default phase2 uses sha1/aes128cbc). RouterOS hides it from a user without the policy " +
				"`sensitive`: a change made on the router is then not detected. Leaving the attribute out " +
				"does not change it on the router.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyKeepalive: &keepalive,
		KeyLocalAddress: {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "IPv6 address of the router to send the tunnel packets from.",
			ValidateFunc:     validateIPv6LocalAddress,
			DiffSuppressFunc: NotUserProvidedOr(ipAddressEqual),
		},
		KeyMtu:  PropMtuRw(),
		KeyName: PropName("Name of the interface."),
		KeyRemoteAddress: propTunnelRemoteAddressRw("The remote end of the tunnel: an IPv6 address (`::` for any) or a " +
			"DNS name, with an interface (`fe80::1%ether1`) or a VRF (`2001:db8::1@vrf1`) where needed."),
		KeyRunning: PropRunningRo,
	}

	// RouterOS leaves out a secret that is not set.
	read := readAnew(resSchema, DefaultRead(resSchema), KeyIpsecSecret)

	return &schema.Resource{
		Description: "An IPIP tunnel over IPv6 (`/interface/ipipv6`): IPv4 packets inside IPv6 ones.",

		CreateContext: thenRead(resSchema, DefaultCreate(resSchema), read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, DefaultUpdate(resSchema), read),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}

// validateIPv6LocalAddress: RouterOS takes neither an IPv4 address nor an
// interface or a VRF behind the address.
func validateIPv6LocalAddress(i interface{}, k string) ([]string, []error) {
	if a, err := netip.ParseAddr(i.(string)); err != nil || !a.Is6() || a.Zone() != "" {
		return nil, []error{fmt.Errorf("expected %s to be an IPv6 address without an interface or a VRF, got %q", k, i)}
	}
	return nil, nil
}
