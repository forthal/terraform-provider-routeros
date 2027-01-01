terraform import routeros_routing_bgp_vpls.customer "name=customer-a"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/bgp/vpls get [print show-ids]]
terraform import routeros_routing_bgp_vpls.customer "*1"
