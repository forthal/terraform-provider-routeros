package routeros

import "slices"

// protectiveAttributes are the attributes that protect the router or its clients:
// without one, somebody can have access who had none, or data goes without
// protection. The warning of the first apply names them first. An attribute of a
// block is there as block.attribute. Not here is what the provider never clears,
// such as the password of a user.
var protectiveAttributes = map[string][]string{
	"/caps-man/access-list": {
		"action", "client_to_client_forwarding", "interface", "mac_address", "mac_address_mask", "private_passphrase", "ssid_regexp",
	},
	"/caps-man/manager":                         {"require_peer_certificate"},
	"/caps-man/manager/interface":               {"forbid"},
	"/caps-man/security":                        {"authentication_types", "disable_pmkid", "eap_methods", "encryption", "group_encryption", "passphrase"},
	"/interface/bridge":                         {"dhcp_snooping"},
	"/interface/ethernet/switch/port-isolation": {"forwarding_override"},
	"/interface/l2tp-client":                    {"ipsec_secret", "use_ipsec"},
	"/interface/vrrp":                           {"password"},
	"/interface/wifi/access-list": {
		"allow_signal_out_of_range", "client_isolation", "interface", "mac_address", "mac_address_mask", "passphrase",
		"signal_range", "ssid_regexp", "time",
	},
	"/interface/wifi/cap":      {"caps_man_certificate_common_names", "certificate", "lock_to_caps_man"},
	"/interface/wifi/capsman":  {"ca_certificate", "certificate", "interfaces", "require_peer_certificate"},
	"/interface/wifi/datapath": {"client_isolation"},
	"/interface/wifi/security": {
		"authentication_types", "disable_pmkid", "eap_certificate_mode", "eap_methods", "eap_tls_certificate", "encryption",
		"group_encryption", "management_encryption", "management_protection", "multi_passphrase_group", "passphrase", "sae_pwe", "wps",
	},
	"/interface/wifi/security/multi-passphrase": {"expires", "isolation"},
	"/interface/wireless":                       {"nv2_preshared_key"},
	"/interface/wireless/access-list":           {"management_protection_key", "private_key", "private_pre_shared_key", "time"},
	"/interface/wireless/cap":                   {"caps_man_certificate_common_names", "lock_to_caps_man"},
	"/interface/wireless/security-profiles": {
		"disable_pmkid", "management_protection_key", "radius_mac_authentication", "static_key_0", "static_key_1", "static_key_2",
		"static_key_3", "static_sta_private_key", "wpa2_pre_shared_key", "wpa_pre_shared_key",
	},
	"/ip/dns":                          {"verify_doh_cert"},
	"/ip/hotspot/ip-binding":           {"address", "mac_address", "type"},
	"/ip/hotspot/profile":              {"mac_auth_password"},
	"/ip/hotspot/user":                 {"password"},
	"/ip/hotspot/user/profile":         {"incoming_filter", "outgoing_filter"},
	"/ip/ipsec/identity":               {"password", "remote_certificate", "remote_key", "secret"},
	"/ip/ipsec/peer":                   {"address"},
	"/ip/ssh":                          {"strong_crypto"},
	"/ipv6/settings":                   {"disable_ipv6"},
	"/ppp/profile":                     {"incoming_filter", "outgoing_filter"},
	"/ppp/secret":                      {"caller_id", "password"},
	"/radius":                          {"secret"},
	"/routing/bgp/connection":          {"input.accept_nlri", "input.filter", "output.filter_chain", "output.filter_select", "remote.allowed_as", "tcp_md5_key"},
	"/routing/bgp/template":            {"input.accept_nlri", "input.filter", "output.filter_chain", "output.filter_select"},
	"/routing/ospf/instance":           {"in_filter_chain", "out_filter_chain", "out_filter_select"},
	"/routing/ospf/interface-template": {"auth", "auth_key"},
	"/snmp/community":                  {"authentication_password", "encryption_password"},
	"/tool/bandwidth-server":           {"allowed_addresses4", "allowed_addresses6"},
	"/user":                            {"address"},
	"/user/aaa":                        {"exclude_groups"},
	"/user-manager/advanced":           {"web_private_password"},
	"/user-manager/router":             {"shared_secret"},
	"/user-manager/user":               {"caller_id", "otp_secret", "password"},
}

// noMatchers are the attributes of a rule that do not say which traffic it is for.
// Each other one that a plan removes is a matcher, and without it the rule is for
// more traffic: it accepts, forwards or lets past the login what it did not before.
var noMatchers = map[string][]string{
	"/interface/bridge/filter":        {"comment", "jump_target", "log_prefix", "new_packet_mark", "place_before"},
	"/interface/ethernet/switch/rule": {"comment", "copy_to_cpu", "mirror", "mirror_ports", "new_dst_ports", "redirect_to_cpu"},
	"/ip/firewall/filter":             {"address_list", "comment", "hw_offload", "jump_target", "log_prefix", "place_before", "reject_with"},
	"/ip/firewall/mangle": {
		"address_list", "comment", "jump_target", "log_prefix", "new_connection_mark", "new_mss", "new_packet_mark", "new_priority",
		"new_routing_mark", "new_ttl", "place_before", "route_dst",
	},
	"/ip/firewall/nat":             {"address_list", "comment", "jump_target", "log_prefix", "place_before", "same_not_by_dst", "to_addresses", "to_ports"},
	"/ip/firewall/raw":             {"address_list", "comment", "jump_target", "log_prefix", "place_before"},
	"/ip/hotspot/walled-garden":    {"comment"},
	"/ip/hotspot/walled-garden/ip": {"comment"},
	"/ipv6/firewall/filter":        {"address_list", "comment", "jump_target", "log_prefix", "place_before", "reject_with"},
	"/ipv6/firewall/mangle": {
		"address_list", "comment", "log_prefix", "new_connection_mark", "new_dscp", "new_hop_limit", "new_mss", "new_packet_mark",
		"new_priority", "new_routing_mark", "place_before",
	},
	"/ipv6/firewall/nat": {"address_list", "comment", "jump_target", "log_prefix", "place_before", "to_address", "to_ports"},
}

// protects tells whether an attribute that is cleared protected the router or its clients.
func protects(path, name string) bool {
	others, rule := noMatchers[path]
	return slices.Contains(protectiveAttributes[path], name) || rule && !slices.Contains(others, name)
}
