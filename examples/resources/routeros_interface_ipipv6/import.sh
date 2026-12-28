terraform import routeros_interface_ipipv6.tunnel "name=ipipv6-tunnel1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/ipipv6 get [print show-ids]]
terraform import routeros_interface_ipipv6.tunnel "*1"
