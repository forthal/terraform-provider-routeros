terraform import routeros_ip_firewall_layer7_protocol.test "name=rdp"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/firewall/layer7-protocol get [print show-ids]]
terraform import routeros_ip_firewall_layer7_protocol.test "*1"
