terraform import routeros_routing_table.test_table "name=to_ISP1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/table get [print show-ids]]
terraform import routeros_routing_table.test_table "*1"
