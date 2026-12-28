terraform import routeros_interface_eoipv6.branch "name=eoipv6-branch"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/eoipv6 get [print show-ids]]
terraform import routeros_interface_eoipv6.branch "*1"
