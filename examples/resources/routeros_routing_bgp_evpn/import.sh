terraform import routeros_routing_bgp_evpn.test "name=bgp-evpn-1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/bgp/evpn get [print show-ids]]
terraform import routeros_routing_bgp_evpn.test "*1"
