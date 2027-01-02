package routeros

import (
	"fmt"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
)

// A removed disabled = true turns an item on, as a new item is, and the plan warns (ADR-0003, decision 8). Where a new item
// is off, a removed disabled = false turns it off. What a new item has is measured (generatedNewValues): without that, and
// for an item that RouterOS made itself, the value stays.

// routerMade are the attributes that tell an item of RouterOS from one that somebody added: a default or built-in entry, a
// dynamic one, and an interface of the hardware, which has the name of its factory. RouterOS does not mark each of its own: nothing tells
// the user admin from others.
var routerMade = []string{"default", "builtin", "dynamic", "default_name"}

// madeByRouter tells whether RouterOS says that it made the item.
func (r leftOutResource) madeByRouter(state cty.Value) bool {
	for _, name := range r.routerMade() {
		switch v := state.GetAttr(name); {
		case v.IsNull() || !v.IsKnown():
		case v.Type() == cty.Bool && v.True(), v.Type() == cty.String && v.AsString() != "":
			return true
		}
	}
	return false
}

// routerMade returns those of routerMade that the resource has.
func (r leftOutResource) routerMade() (names []string) {
	for _, name := range routerMade {
		if attr, ok := r.schema[name]; ok && attr.Computed {
			names = append(names, name)
		}
	}
	return names
}

// withSwitched returns the configuration and the proposed state with what a removed line sets disabled to, as if somebody
// had written it. The checks of a resource in its CustomizeDiff then see that the item goes on: whether a chain of the
// routing filters still accepts a route, and that an XFRM interface has to be replaced for it.
func (r leftOutResource) withSwitched(req *tfprotov5.PlanResourceChangeRequest) (config, proposed *tfprotov5.DynamicValue, err error) {
	if _, ok := r.resets[KeyDisabled]; !ok || isNullValue(req.ProposedNewState) || isNullValue(req.PriorState) {
		return req.Config, req.ProposedNewState, nil
	}
	v, err := r.decode(req.PriorState, req.Config, req.ProposedNewState)
	if err != nil {
		return nil, nil, err
	}
	private, err := r.carried(req.PriorPrivate, v[0])
	if err != nil {
		return nil, nil, err
	}
	to, ok := r.reset(private, v[0], v[1])[KeyDisabled]
	if !ok {
		return req.Config, req.ProposedNewState, nil
	}
	switched := map[string]cty.Value{KeyDisabled: to}
	if config, err = r.replace(v[1], switched); err != nil {
		return nil, nil, err
	}
	proposed, err = r.replace(v[2], switched)
	return config, proposed, err
}

// switchedSentence is what the page says about a removed disabled, with what a new item has.
func (r leftOutResource) switchedSentence(value cty.Value) string {
	line, goes := "disabled = true", "on"
	if value.True() {
		line, goes = "disabled = false", "off"
	}
	text := fmt.Sprintf("Removing the line `%s` turns it %s, and the plan warns.", line, goes)
	if made := r.routerMade(); len(made) > 0 {
		text += fmt.Sprintf(" One that RouterOS made itself stays as it is: `%s` says so.", strings.Join(made, "` or `"))
	}
	return text
}

// switchedWarning is for a plan that turns an item on or off because its line for disabled was removed. A plan that replaces
// an item without the line does so, too, also when nobody ever had it in the configuration. Terraform shows only one of
// several warnings with the same summary, so that names the item, with its .id, and the router. For a value that is not
// known in the plan, the warning comes in the apply, which plans again.
//
// It cannot warn about ignore_changes when an item is replaced: Terraform gives the value of the state as if the
// line was in the configuration. It plans a new item after that, without the value, but shows only errors of that second
// plan. The apply of a new item does not know the old one, so it does not warn for a value that was not known, either.
func (r leftOutResource) switchedWarning(typeName, router string, prior, config, planned cty.Value, replaced bool) []*tfprotov5.Diagnostic {
	value, ok := r.resets[KeyDisabled]
	if !ok || prior.IsNull() || !config.GetAttr(KeyDisabled).IsNull() {
		return nil
	}
	before, now := prior.GetAttr(KeyDisabled), planned.GetAttr(KeyDisabled)
	if before.IsNull() || before.RawEquals(value) || !replaced && !now.RawEquals(value) {
		return nil
	}
	goes, line := "on", "disabled = true"
	if value.True() {
		goes, line = "off", "disabled = false"
	}
	item := switchedItemOf(r.path())
	which := item.what
	for _, name := range []string{KeyName, KeyComment} {
		if attr, ok := r.schema[name]; ok && !attr.Sensitive && !prior.GetAttr(name).IsNull() && prior.GetAttr(name).AsString() != "" {
			which += fmt.Sprintf(" %q", prior.GetAttr(name).AsString())
			break
		}
	}
	which += " (" + prior.GetAttr("id").AsString() + ")"
	if router != "" {
		which += " of " + router
	}
	detail := fmt.Sprintf("The line %s is not in the configuration any more, so the apply turns it %s.", line, goes)
	summary := "disabled was removed from this " + typeName
	if replaced {
		summary = fmt.Sprintf("this %s is replaced without a line for disabled", typeName)
		detail = fmt.Sprintf("The plan replaces it, and the configuration has no line %s, so the new one is %s.", line, goes)
	}
	effect, safe := item.effect(prior, planned), "Safe Mode (safe_mode = true of the provider) undoes that only if the provider itself cannot log in right after it."
	if goes == "off" {
		effect, safe = item.closes, "Use Safe Mode for this apply (safe_mode = true of the provider, with a hosturl of api:// or apis://): "+
			"it undoes the change if the provider cannot log in right after it."
	}
	if effect != "" {
		detail += " " + effect
	}
	return []*tfprotov5.Diagnostic{{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  fmt.Sprintf("The %s goes %s: %s", which, goes, summary),
		Detail:   detail + fmt.Sprintf(" To keep it as it is, put this line into the resource:\n  %s\n\n%s", line, safe),
	}}
}

// switchedItem is what the warning calls the items of a menu, and what it means that one goes on, or off where a new one is.
type switchedItem struct {
	what    string
	opens   string
	closes  string
	accepts string // Instead of opens, for a rule with one of openActions.
}

// openActions are the actions of a rule that let something through, or past the other rules.
var openActions = []string{"accept", "fasttrack-connection", "allow", "bypassed"}

func (i switchedItem) effect(prior, planned cty.Value) string {
	if i.accepts == "" {
		return i.opens
	}
	for _, name := range []string{"action", "type"} {
		if !planned.Type().HasAttribute(name) {
			continue
		}
		v := planned.GetAttr(name)
		if !v.IsKnown() || v.IsNull() {
			v = prior.GetAttr(name)
		}
		// Without an action in the state, RouterOS has its default, which is accept or allow in these menus.
		if v.IsNull() || v.AsString() == "" {
			return i.accepts
		}
		for _, open := range openActions {
			if v.AsString() == open {
				return i.accepts
			}
		}
		return i.opens
	}
	return i.opens
}

func switchedItemOf(path string) switchedItem {
	if item, ok := switchedItems[path]; ok {
		return item
	}
	return switchedItem{what: "item of " + path}
}

// lineLost is for an interface that the router, or Terraform, can need to reach the other side.
const lineLost = "The router can lose its connection to the internet with it, or the one that Terraform itself uses."

// switchedItems are the menus where the warning says more than that an item goes on: where that lets somebody or something in,
// connects the router with another network, or runs something, and where a new item is off, what ends. TestSwitchedItems has the menus that need a line here.
var switchedItems = map[string]switchedItem{
	"/app":                                      {what: "app", closes: "Its containers stop."},
	"/caps-man/access-list":                     {what: "CAPsMAN access rule", opens: "The rule works on the clients again.", accepts: "The rule lets the clients that it fits in again."},
	"/caps-man/interface":                       {what: "CAPsMAN interface", opens: "Its wireless network is there again."},
	"/caps-man/manager/interface":               {what: "CAPsMAN manager interface", closes: "Other entries decide whether CAPs connect through this interface."},
	"/caps-man/provisioning":                    {what: "provisioning rule", opens: "The radios that it fits get wireless networks from it again."},
	"/certificate/scep-server":                  {what: "SCEP server", opens: "Devices can ask it for certificates again."},
	"/certificate/scep-server/ra":               {what: "SCEP registration authority", opens: "Devices can ask for certificates through it again."},
	"/disk":                                     {what: "disk", opens: "It is connected again, and what it shares can be reached."},
	"/file/sync":                                {what: "file sync", opens: "The files go to the other side again, or come from there."},
	"/interface/6to4":                           {what: "6to4 tunnel", opens: "Its network is connected with this router again."},
	"/interface/bridge/filter":                  {what: "bridge filter rule", opens: "The rule works on the traffic again.", accepts: "The rule lets traffic through again, which the rules after it may refuse."},
	"/interface/bridge/nat":                     {what: "bridge NAT rule", opens: "The rule works on the traffic again."},
	"/interface/bridge/port":                    {what: "bridge port", opens: "The interface is in the bridge again."},
	"/interface/dot1x/client":                   {what: "802.1X client", opens: "The router logs in to the network at this port again."},
	"/interface/dot1x/server":                   {what: "802.1X server", opens: "The port asks for a login again."},
	"/interface/eoip":                           {what: "EoIP tunnel", opens: "Its network is connected with this router again."},
	"/interface/eoipv6":                         {what: "EoIPv6 tunnel", opens: "Its network is connected with this router again."},
	"/interface/gre":                            {what: "GRE tunnel", opens: "Its network is connected with this router again."},
	"/interface/gre6":                           {what: "GRE6 tunnel", opens: "Its network is connected with this router again."},
	"/interface/ipip":                           {what: "IPIP tunnel", opens: "Its network is connected with this router again."},
	"/interface/ipipv6":                         {what: "IPIPv6 tunnel", opens: "Its network is connected with this router again."},
	"/interface/l2tp-client":                    {what: "L2TP client", closes: lineLost},
	"/interface/l2tp-ether":                     {what: "L2TP-Ether tunnel", closes: lineLost},
	"/interface/l2tp-server":                    {what: "L2TP server binding", opens: "Its user is connected through this interface again."},
	"/interface/lte":                            {what: "LTE interface", opens: "The router is connected with the mobile network again."},
	"/interface/macsec":                         {what: "MACsec interface", opens: "Its network is connected with this router again."},
	"/interface/ovpn-client":                    {what: "OpenVPN client", opens: "Its network is connected with this router again."},
	"/interface/ovpn-server":                    {what: "OpenVPN server binding", opens: "Its user is connected through this interface again."},
	"/interface/pppoe-client":                   {what: "PPPoE client", closes: lineLost},
	"/interface/pppoe-server":                   {what: "PPPoE server binding", opens: "Its user is connected through this interface again."},
	"/interface/pppoe-server/server":            {what: "PPPoE server", closes: "Its clients lose their connection, and nobody can log in to it."},
	"/interface/pptp-client":                    {what: "PPTP client", closes: lineLost},
	"/interface/pptp-server":                    {what: "PPTP server binding", opens: "Its user is connected through this interface again."},
	"/interface/sstp-client":                    {what: "SSTP client", closes: lineLost},
	"/interface/sstp-server":                    {what: "SSTP server binding", opens: "Its user is connected through this interface again."},
	"/interface/vpls":                           {what: "VPLS tunnel", opens: "Its network is connected with this router again."},
	"/interface/vxlan":                          {what: "VXLAN", opens: "Its network is connected with this router again."},
	"/interface/vxlan/vteps":                    {what: "VTEP of a VXLAN", opens: "Its network is connected with this router again."},
	"/interface/w60g":                           {what: "60 GHz interface", opens: "Its wireless link is there again."},
	"/interface/w60g/station":                   {what: "60 GHz station", opens: "This station can connect again."},
	"/interface/wifi":                           {what: "WiFi interface", opens: "Its wireless network is there again."},
	"/interface/wifi/access-list":               {what: "WiFi access rule", opens: "The rule works on the clients again.", accepts: "The rule lets the clients that it fits in again."},
	"/interface/wifi/configuration":             {what: "WiFi configuration", opens: "The interfaces that use it have its settings again, and their wireless networks can be there again."},
	"/interface/wifi/network":                   {what: "WiFi network", opens: "This wireless network is there again."},
	"/interface/wifi/network/radio":             {what: "radio of the WiFi networks", opens: "Its wireless networks are there again."},
	"/interface/wifi/provisioning":              {what: "provisioning rule", opens: "The radios that it fits get wireless networks from it again."},
	"/interface/wifi/security":                  {what: "WiFi security profile", opens: "The interfaces that use it have its settings again."},
	"/interface/wifi/security/multi-passphrase": {what: "WiFi passphrase", opens: "Who knows this passphrase can connect again."},
	"/interface/wireguard":                      {what: "WireGuard interface", opens: "Its peers can connect to the router again."},
	"/interface/wireguard/peers":                {what: "WireGuard peer", opens: "This peer can connect to the router again."},
	"/interface/wireless":                       {what: "wireless interface", opens: "Its wireless network is there again."},
	"/interface/wireless/access-list":           {what: "wireless access rule", opens: "The rule works on the clients again, and can let them in."},
	"/interface/wireless/connect-list":          {what: "wireless connect rule", opens: "The rule decides again which networks the router connects to."},
	"/interface/xfrm":                           {what: "XFRM interface", opens: "Its network is connected with this router again."},
	"/ip/address":                               {what: "IP address", opens: "The router can be reached at this address again."},
	"/ip/dhcp-relay":                            {what: "DHCP relay", closes: "The devices behind it get no address through this router any more."},
	"/ip/dhcp-server":                           {what: "DHCP server", opens: "Devices get addresses from it again."},
	"/ip/dhcp-server/alert":                     {what: "DHCP alert", closes: "The router does not report unknown DHCP servers there any more."},
	"/ip/dns/static":                            {what: "DNS record", opens: "The router answers with it again."},
	"/ip/firewall/address-list":                 {what: "entry of an address list", opens: "The address is in the list again, for each rule that uses the list, also one that lets it in."},
	"/ip/firewall/filter":                       {what: "filter rule", opens: "The rule works on the traffic again.", accepts: "The rule lets traffic through again, which the rules after it may refuse."},
	"/ip/firewall/mangle":                       {what: "mangle rule", opens: "The rule works on the traffic again."},
	"/ip/firewall/nat":                          {what: "NAT rule", opens: "The rule translates addresses again. One that leads to a host behind the router makes that reachable."},
	"/ip/firewall/raw":                          {what: "raw rule", opens: "The rule works on the traffic again.", accepts: "The rule lets traffic through again, which the rules after it may refuse."},
	"/ip/hotspot":                               {what: "HotSpot server", closes: "Nobody has to log in on its interface any more."},
	"/ip/hotspot/ip-binding":                    {what: "HotSpot binding", opens: "The binding works again.", accepts: "The host gets past the login of the HotSpot again."},
	"/ip/hotspot/user":                          {what: "HotSpot user", opens: "Who has its password can log in to the HotSpot again."},
	"/ip/hotspot/walled-garden":                 {what: "walled garden rule", opens: "The rule works again.", accepts: "Everybody gets there without a login to the HotSpot again."},
	"/ip/hotspot/walled-garden/ip":              {what: "walled garden rule", opens: "The rule works again.", accepts: "Everybody gets there without a login to the HotSpot again."},
	"/ip/ipsec/identity":                        {what: "IPsec identity", opens: "Who can prove this identity can connect to the router again."},
	"/ip/ipsec/peer":                            {what: "IPsec peer", opens: "This peer can connect to the router again."},
	"/ip/ipsec/policy":                          {what: "IPsec policy", opens: "The traffic that it fits goes through IPsec again."},
	"/ip/ipsec/proposal":                        {what: "IPsec proposal", opens: "Its algorithms can be agreed on again."},
	"/ip/nat-pmp/interfaces":                    {what: "NAT-PMP interface", opens: "Devices there can open ports of the router again, while NAT-PMP is on."},
	"/ip/proxy/access":                          {what: "web proxy rule", opens: "The rule works again.", accepts: "The rule lets clients through the web proxy again."},
	"/ip/reverse-proxy":                         {what: "reverse proxy entry", opens: "The server behind it can be reached through the router again."},
	"/ip/route":                                 {what: "route", opens: "Traffic can take this route again."},
	"/ip/smb/shares":                            {what: "SMB share", opens: "The folder is shared again."},
	"/ip/smb/users":                             {what: "SMB user", opens: "This user can open the shared folders of the router again."},
	"/ip/socks/access":                          {what: "SOCKS rule", opens: "The rule works again.", accepts: "The rule lets clients through the SOCKS server again."},
	"/ip/socks/users":                           {what: "SOCKS user", opens: "Who has its password can use the SOCKS server again."},
	"/ip/socksify":                              {what: "socksify service", closes: "The connections that NAT rules send to it do not get through any more."},
	"/ip/tftp":                                  {what: "TFTP rule", opens: "Its files can be read over TFTP again, or written, without a login."},
	"/ip/upnp/interfaces":                       {what: "UPnP interface", opens: "Devices there can open ports of the router again, while UPnP is on."},
	"/ipv6/address":                             {what: "IPv6 address", opens: "The router can be reached at this address again."},
	"/ipv6/firewall/address-list":               {what: "entry of an address list", opens: "The address is in the list again, for each rule that uses the list, also one that lets it in."},
	"/ipv6/firewall/filter":                     {what: "filter rule", opens: "The rule works on the traffic again.", accepts: "The rule lets traffic through again, which the rules after it may refuse."},
	"/ipv6/firewall/mangle":                     {what: "mangle rule", opens: "The rule works on the traffic again."},
	"/ipv6/firewall/nat":                        {what: "NAT rule", opens: "The rule translates addresses again. One that leads to a host behind the router makes that reachable."},
	"/ipv6/firewall/raw":                        {what: "raw rule", opens: "The rule works on the traffic again.", accepts: "The rule lets traffic through again, which the rules after it may refuse."},
	"/ipv6/route":                               {what: "IPv6 route", opens: "Traffic can take this route again."},
	"/ppp/secret":                               {what: "PPP account", opens: "Who has its password can log in to the VPN and PPP servers of the router again."},
	"/radius":                                   {what: "RADIUS server", opens: "The router asks it again about the logins of its services, and lets in whom it accepts."},
	"/routing/bgp/connection":                   {what: "BGP connection", opens: "The router exchanges routes over it again."},
	"/routing/filter/rule":                      {what: "routing filter rule", opens: "The rule decides about routes again."},
	"/routing/rule":                             {what: "routing rule", opens: "The rule decides about routes again."},
	"/snmp/community":                           {what: "SNMP community", opens: "Who knows it can ask the router over SNMP again, while SNMP is on."},
	"/system/logging":                           {what: "logging rule", opens: "The router logs what fits it again, also to another host."},
	"/system/scheduler":                         {what: "scheduler entry", opens: "The router runs its script again."},
	"/tool/netwatch":                            {what: "Netwatch entry", opens: "It checks its host again, and runs its scripts."},
	"/tool/romon/port":                          {what: "RoMON port", opens: "The router can be managed through this port again, while RoMON is on."},
	"/user":                                     {what: "user", opens: "Somebody can log in to the router with this account again."},
	"/user-manager/router":                      {what: "User Manager router", opens: "This router can ask User Manager about logins again."},
	"/user-manager/user":                        {what: "User Manager user", opens: "Who has its password can log in again wherever User Manager decides."},
	"/zerotier":                                 {what: "ZeroTier instance", opens: "The router is in its ZeroTier networks again."},
	"/zerotier/controller":                      {what: "ZeroTier controller", opens: "It lets members into its network again."},
	"/zerotier/interface":                       {what: "ZeroTier interface", opens: "The router is in this ZeroTier network again."},
}
