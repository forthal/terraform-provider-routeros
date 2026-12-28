terraform import routeros_interface_ethernet_switch_port_isolation.test "name=ether1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/ethernet/switch/port-isolation get [print show-ids]]
terraform import routeros_interface_ethernet_switch_port_isolation.test "*1"
