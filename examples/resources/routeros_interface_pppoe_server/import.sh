terraform import routeros_interface_pppoe_server.test "name=pppoe-in1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/pppoe-server get [print show-ids]]
terraform import routeros_interface_pppoe_server.test "*1"
