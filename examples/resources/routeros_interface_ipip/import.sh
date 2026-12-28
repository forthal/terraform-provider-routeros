terraform import routeros_interface_ipip.ipip_hq "name=ipip-hq-1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/ipip get [print show-ids]]
terraform import routeros_interface_ipip.ipip_hq "*1"
