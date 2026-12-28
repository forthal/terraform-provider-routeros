terraform import routeros_routing_id.test "name=router-id-test"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/id get [print show-ids]]
terraform import routeros_routing_id.test "*1"
