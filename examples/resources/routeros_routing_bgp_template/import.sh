terraform import routeros_routing_bgp_template.test "name=test-template"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/routing/bgp/template get [print show-ids]]
terraform import routeros_routing_bgp_template.test "*3"
