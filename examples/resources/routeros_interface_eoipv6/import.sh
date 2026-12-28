#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/interface/eoipv6 get [print show-ids]]
terraform import routeros_interface_eoipv6.branch "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_interface_eoipv6.branch "name=eoipv6-branch"
