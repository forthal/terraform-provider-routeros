#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/routing/pimsm/instance get [print show-ids]]
terraform import routeros_routing_pimsm_instance.lan "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_routing_pimsm_instance.lan "name=pimsm-lan"
