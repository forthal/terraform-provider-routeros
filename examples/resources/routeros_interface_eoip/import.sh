terraform import routeros_interface_eoip.eoip_tunnel1 "name=eoip-tunnel1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/eoip get [print show-ids]]
terraform import routeros_interface_eoip.eoip_tunnel1 "*1"
