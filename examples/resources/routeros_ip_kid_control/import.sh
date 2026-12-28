#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/ip/kid-control get [print show-ids]]
terraform import routeros_ip_kid_control.anna "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_ip_kid_control.anna "name=anna"
