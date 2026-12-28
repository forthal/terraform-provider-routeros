terraform import routeros_interface_gre6.gre_hq "name=gre-hq-ipv6"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/gre6 get [print show-ids]]
terraform import routeros_interface_gre6.gre_hq "*1"
