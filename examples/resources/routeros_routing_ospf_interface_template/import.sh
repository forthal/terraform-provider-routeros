#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/routing/ospf/interface-template get [print show-ids]]
terraform import routeros_routing_ospf_interface_template.test_routing_ospf_interface_template "*0"
#Or you can import a resource using one of its attributes
terraform import routeros_routing_ospf_interface_template.test_routing_ospf_interface_template "comment=backbone"
