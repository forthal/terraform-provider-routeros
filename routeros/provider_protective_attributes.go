package routeros

import (
	"maps"
	"slices"
	"strings"
)

// protectiveAttributes are the attributes that protect the router or its clients:
// without one, the router can let in, let through or accept more than before, or
// data goes without protection. So are the lists that a firewall goes by. The
// warning of the first apply names them first. An attribute of a block is there as
// block.attribute. Not here is what the provider never clears, such as the password
// of a user, nor what only closes when it is cleared, such as the password of a
// client or a yes that allows something, and so for the defaults of the provider.
var protectiveAttributes = map[string][]string{
	"/app": {"environment"}, // it often has the passwords of the containers
	"/caps-man/access-list": {
		"action", "interface", "mac_address", "mac_address_mask", "private_passphrase", "signal_range", "ssid_regexp",
		"time", "vlan_mode",
	},
	"/caps-man/datapath":          {"arp", "interface_list", "vlan_mode"},
	"/caps-man/manager":           {"ca_certificate", "certificate", "require_peer_certificate"},
	"/caps-man/manager/interface": {"forbid"},
	"/caps-man/provisioning":      {"common_name_regexp", "hw_supported_modes", "identity_regexp", "ip_address_ranges", "radio_mac"},
	"/caps-man/security": {
		"authentication_types", "disable_pmkid", "eap_methods", "encryption", "group_encryption", "passphrase",
	},
	"/container":        {"user"},
	"/container/mounts": {"mode"}, // Without ro the container writes to the files of the router, and without noexec it can run them.
	"/interface/6to4":   {"ipsec_secret"},
	"/interface/bridge": {"arp", "dhcp_snooping", "dhcpv6_snooping", "igmp_snooping", "ra_guard", "vlan_filtering"},
	"/interface/bridge/port": {
		"bpdu_guard", "frame_types", "learn", "mvrp_registrar_state", "pvid", "restricted_role", "restricted_tcn", "tag_stacking",
	},
	"/disk": {
		"mount_read_only", "nvme_tcp_server_allow_host_name", "nvme_tcp_server_password", "smb_encryption",
		"smb_server_encryption", "smb_server_password", "smb_server_user",
	},
	"/file/sync":                                {"password"}, // without one, RouterOS makes no IPsec connection
	"/interface/bridge/settings":                {"use_ip_firewall", "use_ip_firewall_for_pppoe", "use_ip_firewall_for_vlan"},
	"/interface/ethernet/switch":                {"drop_if_no_vlan_assignment_on_ports"},
	"/interface/ethernet/switch/host":           {"drop"},
	"/interface/ethernet/switch/port-isolation": {"forwarding_override"},
	"/interface/eoip":                           {"arp", "ipsec_secret"},
	"/interface/eoipv6":                         {"arp", "ipsec_secret"},
	"/interface/gre":                            {"ipsec_secret"},
	"/interface/gre6":                           {"ipsec_secret"},
	"/interface/ipip":                           {"ipsec_secret"},
	"/interface/l2tp-client":                    {"ipsec_secret", "use_ipsec"},
	"/interface/list":                           {"exclude"},
	"/interface/macvlan":                        {"arp"},
	"/interface/ovpn-server/server":             {"default_profile", "require_client_certificate", "tls_version"},
	"/interface/vlan":                           {"arp"},
	"/interface/vpls":                           {"arp", "bridge_horizon"},
	"/interface/pptp-client":                    {"allow"}, // the default has pap, which sends the password as it is
	"/interface/pptp-server/server":             {"authentication", "default_profile"},
	"/interface/vrrp":                           {"password"},
	"/interface/vxlan":                          {"arp"},
	"/interface/wifi/access-list": {
		"action", "allow_signal_out_of_range", "client_isolation", "days", "interface", "mac_address", "mac_address_mask",
		"multi_passphrase_group", "passphrase", "signal_range", "ssid_regexp", "time",
	},
	"/interface/wifi/cap": {
		"caps_man_addresses", "caps_man_certificate_common_names", "caps_man_names", "certificate", "lock_to_caps_man",
	},
	"/interface/wifi/capsman":  {"ca_certificate", "certificate", "interfaces", "require_peer_certificate"},
	"/interface/wifi/datapath": {"bridge_horizon", "client_isolation", "interface_list"},
	"/interface/wifi/network": {
		"datapath_bridge_horizon", "datapath_client_isolation", "datapath_interface_list", "labels", "security_authentication_types",
		"security_beacon_protection", "security_dh_groups", "security_disable_pmkid", "security_eap_certificate_mode",
		"security_eap_methods", "security_eap_tls_certificate", "security_encryption", "security_group_encryption",
		"security_management_encryption", "security_management_protection", "security_multi_passphrase_group",
		"security_passphrase", "security_sae_anti_clogging_threshold", "security_sae_max_failure_rate", "security_sae_pwe",
		"security_wps",
	},
	"/interface/wifi/network/radio": {"labels", "security_authentication_types"},
	"/interface/wifi/provisioning":  {"address_ranges", "common_name_regexp", "identity_regexp", "supported_bands", "supported_hw_caps"},
	"/interface/wifi/security": {
		"authentication_types", "beacon_protection", "dh_groups", "disable_pmkid", "eap_certificate_mode", "eap_methods", "eap_tls_certificate",
		"encryption", "group_encryption", "management_encryption", "management_protection", "multi_passphrase_group",
		"passphrase", "sae_anti_clogging_threshold", "sae_max_failure_rate", "sae_pwe", "wps",
	},
	"/interface/wifi/security/multi-passphrase": {"expires", "isolation"},
	"/interface/wireless":                       {"nv2_preshared_key"},
	"/interface/wireless/access-list":           {"management_protection_key", "private_key", "private_pre_shared_key", "time"},
	"/interface/wireless/cap": {
		"caps_man_addresses", "caps_man_certificate_common_names", "caps_man_names", "certificate", "lock_to_caps_man",
	},
	"/interface/wireless/security-profiles": {
		"disable_pmkid", "management_protection_key", "radius_mac_authentication", "static_key_0", "static_key_1",
		"static_key_2", "static_key_3", "static_sta_private_key", "wpa2_pre_shared_key", "wpa_pre_shared_key",
	},
	"/ip/dhcp-client":                 {"use_peer_dns"},
	"/ip/dhcp-server/lease":           {"address_lists", "block_access"},
	"/ip/dns":                         {"use_doh_server", "verify_doh_cert"},
	"/ip/dns/adlist":                  {"file", "url"},
	"/ip/dns/forwarders":              {"doh_servers"},
	"/ip/dns/static":                  {"address_list"},
	"/ip/firewall/layer7-protocol":    {"regexp"},
	"/ip/hotspot/ip-binding":          {"address", "mac_address", "type"},
	"/ip/hotspot/profile":             {"mac_auth_password"},
	"/ip/hotspot/user":                {"limit_bytes_in", "limit_bytes_out", "limit_bytes_total", "password"},
	"/ip/hotspot/user/profile":        {"address_list", "incoming_filter", "outgoing_filter"},
	"/ip/ipsec/identity":              {"password", "remote_certificate", "remote_key", "secret"},
	"/ip/ipsec/mode-config":           {"src_address_list"},
	"/ip/ipsec/peer":                  {"address"},
	"/ip/ipsec/policy/group":          {"interface"}, // Without it the policies look at all traffic.
	"/ip/kid-control":                 {"fri", "mon", "sat", "sun", "thu", "tue", "wed"},
	"/ip/route":                       {"blackhole"},
	"/ip/smb/shares":                  {"invalid_users", "read_only", "require_encryption", "valid_users"},
	"/ip/smb/users":                   {"password", "read_only"},
	"/ip/socks":                       {"auth_method", "version", "vrf"},
	"/ip/socks/users":                 {"only_one"},
	"/ip/ssh":                         {"strong_crypto"},
	"/ipv6/dhcp-client":               {"use_peer_dns"},
	"/ipv6/dhcp-server":               {"address_lists"},
	"/ipv6/nd/settings":               {"router_advertisement_ignored_options"},
	"/system/ntp/client/servers":      {"auth_key"},
	"/ipv6/route":                     {"blackhole"},
	"/ip/neighbor/discovery-settings": {"discover_interface_list", "mode", "protocol"}, // who hears the name and the version of the router, and whose packets it reads
	"/ip/settings":                    {"rp_filter", "tcp_syncookies"},
	"/tool/netwatch":                  {"check_certificate"},
	"/ipv6/settings": {
		"accept_redirects", "accept_router_advertisements", "accept_router_advertisements_on", "disable_ipv6", "disable_link_local_address",
	},
	"/mpls/ldp":                  {"tcp_md5_key", "vrf"},
	"/mpls/ldp/accept-filter":    {"neighbor", "prefix", "vrf"},
	"/mpls/ldp/advertise-filter": {"neighbor", "prefix", "vrf"},
	"/mpls/ldp/neighbor":         {"tcp_md5_key"},
	"/iot/mqtt/brokers":          {"ssl"},
	"/ip/media":                  {"allowed_hostname", "allowed_ip", "path"},
	"/ppp/profile": {
		"address_list", "bridge_horizon", "incoming_filter", "interface_list", "only_one", "outgoing_filter",
		"use_encryption", "use_upnp",
	},
	"/ppp/secret": {"caller_id", "limit_bytes_in", "limit_bytes_out", "password", "profile", "service"},
	"/radius":     {"certificate", "protocol", "secret"},
	"/routing/bgp/connection": {
		"input.accept_communities", "input.accept_ext_communities", "input.accept_large_communities", "input.accept_nlri",
		"input.accept_unknown", "input.filter", "input.filter_communities", "input.filter_ext_communities",
		"input.filter_large_communities", "input.filter_nlri", "input.filter_unknown", "input.limit_process_routes_ipv4",
		"input.limit_process_routes_ipv6", "listen", "local.role", "output.filter_chain", "output.filter_select",
		"remote.address", "remote.allowed_as", "remote.as", "remote.ttl", "tcp_md5_key", "templates",
	},
	"/routing/bgp/template": {
		"input.accept_communities", "input.accept_ext_communities", "input.accept_large_communities", "input.accept_nlri",
		"input.accept_unknown", "input.filter", "input.filter_communities", "input.filter_ext_communities",
		"input.filter_large_communities", "input.filter_nlri", "input.filter_unknown", "input.limit_process_routes_ipv4",
		"input.limit_process_routes_ipv6", "output.filter_chain", "output.filter_select", "templates",
	},
	"/routing/bgp/vpn":                       {"export.filter_chain", "export.filter_select", "import.filter_chain"},
	"/routing/bgp/vpls":                      {"bridge_horizon", "interface_list", "vrf"},
	"/routing/isis/instance":                 {"in_filter_chain", "l1_out_filter_chain", "l1_out_filter_select", "l2_out_filter_chain", "l2_out_filter_select"},
	"/routing/isis/interface-template":       {"passive"},
	"/routing/ospf/instance":                 {"in_filter_chain", "out_filter_chain", "out_filter_select"},
	"/routing/ospf/interface-template":       {"auth", "auth_key", "interfaces", "networks", "passive", "prefix_list"},
	"/routing/pimsm/igmp-interface-template": {"interfaces"},
	"/routing/pimsm/interface-template":      {"interfaces"},
	"/routing/rip/instance":                  {"in_filter_chain", "out_filter_chain", "out_filter_select"},
	"/routing/rip/interface-template":        {"interfaces", "key_chain", "mode", "password"},
	"/routing/settings":                      {"connected_in_chain", "dynamic_in_chain"},
	"/snmp/community": {
		"authentication_password", "authentication_protocol", "encryption_password", "encryption_protocol", "read_access",
		"security",
	},
	"/system/logging/action":   {"email_start_tls"},
	"/tool/bandwidth-server":   {"allowed_addresses4", "allowed_addresses6"},
	"/tool/sms":                {"allowed_number", "secret"},
	"/tr069-client":            {"connection_request_password", "connection_request_username"},
	"/user":                    {"address"},
	"/user-manager/advanced":   {"web_private_password"},
	"/user-manager/limitation": {"download_limit", "transfer_limit", "upload_limit"},
	"/user-manager/profile":    {"validity"},
	"/user-manager/router":     {"shared_secret"},
	"/user-manager/user":       {"attributes", "caller_id", "otp_secret", "password"},
	"/user-manager/user/group": {"attributes"},
	"/user/aaa":                {"default_group", "exclude_groups"},
	"/user/group":              {"skin"},
	"/user/settings":           {"minimum_categories", "minimum_password_length"},
}

// protectiveFalses are those whose false protects, and not their true: without it,
// clients reach each other, or a MAC address is enough to log in, or the router
// announces the prefix of the address to its clients, or it gets no answer from a DNS
// server whose certificate it cannot check, or every router on the link becomes a neighbor
// that it takes labels from. An app can open connections to the outside, or
// gets a rule of the reverse proxy, and the web server offers again what somebody turned off.
// A tunnel with the fast path goes past the firewall and IPsec, a VXLAN learns where to send
// to from every packet, and a port of a bridge gets the traffic for others. What a switch chip
// or the fast way through a bridge passes on does not go through the filter of the bridge.
var protectiveFalses = map[string][]string{
	"/app":                     {"network_outgoing_access", "use_https"},
	"/caps-man/access-list":    {"client_to_client_forwarding"},
	"/interface/bridge":        {"fast_forward"},
	"/interface/bridge/port":   {"broadcast_flood", "hw", "unknown_multicast_flood", "unknown_unicast_flood"},
	"/interface/eoip":          {"allow_fast_path"},
	"/interface/gre":           {"allow_fast_path"},
	"/interface/ipip":          {"allow_fast_path"},
	"/interface/vxlan":         {"allow_fast_path", "hw", "learning"},
	"/ip/dns/forwarders":       {"verify_doh_cert"},
	"/ip/hotspot/user/profile": {"add_mac_cookie"},
	"/ip/service/webserver": {
		"acme_plain", "crl_plain", "graphs_plain", "graphs_secure", "index_plain", "index_secure", "rest_plain", "rest_secure",
		"scep_plain", "webfig_plain", "webfig_secure",
	},
	"/ipv6/address":                    {"advertise"},
	"/ipv6/settings":                   {"forward"},
	"/ip/firewall/connection/tracking": {"loose_tcp_tracking"},
	"/ip/settings":                     {"ip_forward"},
	"/mpls/ldp/interface":              {"accept_dynamic_neighbors"},
}

// UndecidedProtection says what a person has to decide before a menu gets a resource, for the attributes of it that a plan
// can clear. A rule with matchers has to be in noMatchers, or harmless for its action: rule is for each menu of items with
// an action, also without a chain, such as /ip/proxy/access. And an attribute that protects in another menu is in one of the
// tables for this one, too, or harmless. The generator of resources stops for it (tools/schema_changes).
func UndecidedProtection(menu string, rule bool, clears []string, harmless func(attribute string) bool) []string {
	if _, decided := noMatchers[menu]; decided {
		return nil
	}
	if rule && !harmless("action") {
		return []string{"it has an action, so it is a rule with matchers: add " + menu + " to noMatchers (routeros/provider_protective_attributes.go), " +
			"with the attributes that do not say which traffic it is for; or say in harmless for action why it is none"}
	}
	var out []string
	for _, name := range clears {
		if protects(menu, name) || slices.Contains(protectiveFalses[menu], name) || harmless(name) {
			continue
		}
		var others []string
		for _, other := range slices.Sorted(maps.Keys(protectiveAttributes)) {
			if slices.Contains(protectiveAttributes[other], name) {
				others = append(others, other)
			}
		}
		if len(others) > 0 {
			out = append(out, name+" protects in "+strings.Join(others[:min(3, len(others))], ", ")+": add it to protectiveAttributes for "+menu+
				" (routeros/provider_protective_attributes.go), or say in harmless why it does not protect here")
		}
	}
	return out
}

// noMatchers are the attributes of a rule that do not say which traffic it is for.
// Each other one that a plan removes, or sets to a default, is a matcher, and
// without it the rule is for more traffic, networks or clients than before.
var noMatchers = map[string][]string{
	"/interface/bridge/filter": {"comment", "jump_target", "log_prefix", "new_packet_mark", "passthrough", "place_before"},
	"/interface/bridge/nat": {
		"comment", "jump_target", "log", "log_prefix", "new_packet_mark", "new_priority", "passthrough", "place_before",
		"to_arp_reply_mac_address", "to_dst_mac_address", "to_src_mac_address",
	},
	"/interface/ethernet/switch/rule": {"comment", "copy_to_cpu", "mirror", "mirror_ports", "new_dst_ports", "redirect_to_cpu"},
	"/ip/firewall/filter":             {"address_list", "comment", "hw_offload", "jump_target", "log_prefix", "place_before", "reject_with"},
	"/ip/firewall/mangle": {
		"address_list", "address_list_timeout", "comment", "jump_target", "log", "log_prefix", "new_connection_mark", "new_mss", "new_packet_mark", "new_priority",
		"new_routing_mark", "new_ttl", "place_before", "route_dst",
	},
	"/ip/firewall/nat":                 {"address_list", "comment", "jump_target", "log_prefix", "place_before", "same_not_by_dst", "to_addresses", "to_ports"},
	"/ip/firewall/raw":                 {"address_list", "comment", "jump_target", "log_prefix", "place_before"},
	"/interface/wireless/connect-list": {"comment"},
	"/ip/hotspot/walled-garden":        {"comment"},
	"/ip/hotspot/walled-garden/ip":     {"comment"},
	"/ip/proxy/access":                 {"action_data", "comment"},
	"/ip/proxy/cache":                  {"comment"},
	"/ip/proxy/direct":                 {"comment"},
	"/ip/socks/access":                 {"comment"},
	"/ipv6/firewall/filter":            {"address_list", "comment", "jump_target", "log", "log_prefix", "place_before", "reject_with"},
	"/ipv6/firewall/raw":               {"address_list", "comment", "jump_target", "log", "log_prefix", "place_before"},
	"/ipv6/firewall/mangle": {
		"address_list", "comment", "log", "log_prefix", "new_connection_mark", "new_dscp", "new_hop_limit", "new_mss", "new_packet_mark",
		"new_priority", "new_routing_mark", "place_before",
	},
	"/routing/rule":      {"comment"},
	"/ipv6/firewall/nat": {"address_list", "comment", "jump_target", "log_prefix", "place_before", "to_address", "to_ports"},
}

// neverProtects are attributes that a removed line sets back, which let in or through no more
// than before in any menu, and why. One whose meaning depends on the menu is not here.
var neverProtects = map[string][]string{
	"It says for how long or how often, and lets nobody in.":         {"arp_timeout", "keepalive", "loop_protect_disable_time", "loop_protect_send_interval"},
	"It looks for a loop, and no more: without it, all others stay.": {"loop_protect"},
	"It is about the size of the packets, and not whose they are.":   {"clamp_tcp_mss", "dont_fragment", "mtu"},
	"A new item has it off, and nothing says that off lets in more.": {"arp_accept"},
}

// UndecidedResets says what a person has to decide before a removed line sets an attribute back to what a new item has
// (generatedNewValues): whether the router or its clients had protection from it. Each is in protectiveAttributes, in
// protectiveFalses, in noMatchers or in neverProtects, or harmless says why it protects nothing here.
func UndecidedResets(menu string, resets []string, harmless func(attribute string) bool) (out []string) {
	for _, name := range resets {
		decided := protects(menu, name) || slices.Contains(protectiveFalses[menu], name) || slices.Contains(noMatchers[menu], name)
		for _, names := range neverProtects {
			decided = decided || slices.Contains(names, name)
		}
		if !decided && !harmless(name) {
			out = append(out, name+": a removed line sets it back to what a new item has: add it to protectiveAttributes for "+menu+
				" (routeros/provider_protective_attributes.go), or to protectiveFalses where its false protects, or say in harmless why it lets nothing in or through")
		}
	}
	return out
}

// Protects tells the generator the same of an attribute.
func Protects(menu, attribute string) bool { return protects(menu, attribute) }

// ProtectsOff tells it the same of an attribute whose false protects.
func ProtectsOff(menu, attribute string) bool {
	return slices.Contains(protectiveFalses[menu], attribute)
}

// protects tells whether an attribute that is cleared, or set to a default, protected
// the router or its clients.
func protects(path, name string) bool {
	others, rule := noMatchers[path]
	return slices.Contains(protectiveAttributes[path], name) || rule && !slices.Contains(others, name)
}
