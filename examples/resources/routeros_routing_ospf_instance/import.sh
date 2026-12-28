terraform import routeros_routing_ospf_instance.test_routing_ospf_instance "name=test_routing_ospf_instance"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/ospf/instance get [print show-ids]]
terraform import routeros_routing_ospf_instance.test_routing_ospf_instance "*0"
