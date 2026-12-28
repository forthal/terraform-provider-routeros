terraform import routeros_routing_rip_instance.lan "name=rip-lan"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/rip/instance get [print show-ids]]
terraform import routeros_routing_rip_instance.lan "*1"
