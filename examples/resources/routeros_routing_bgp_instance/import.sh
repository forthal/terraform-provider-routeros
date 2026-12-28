terraform import routeros_routing_bgp_instance.test "name=bgp-instance-1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/bgp/instance get [print show-ids]]
terraform import routeros_routing_bgp_instance.test "*3"
