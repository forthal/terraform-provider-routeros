terraform import routeros_routing_bgp_vpn.test "name=bgp-mpls-vpn-test"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/bgp/vpn get [print show-ids]]
terraform import routeros_routing_bgp_vpn.test "*1"
