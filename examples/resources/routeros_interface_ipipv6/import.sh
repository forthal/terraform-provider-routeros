#The ID can be found via API or the terminal
#The command for the terminal is -> /interface/ipipv6/print show-ids
terraform import routeros_interface_ipipv6.tunnel "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_interface_ipipv6.tunnel "name=ipipv6-tunnel1"
