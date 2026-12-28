#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/interface/ethernet/switch/host get [print show-ids]]
terraform import routeros_interface_ethernet_switch_host.test "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_interface_ethernet_switch_host.test "mac_address=02:00:00:00:01:01"
#Or you can import a resource using one of its attributes (a switch host has no name)
