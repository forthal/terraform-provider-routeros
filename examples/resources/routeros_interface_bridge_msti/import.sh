#The ID can be found via API or the terminal
#The command for the terminal is -> /interface/bridge/msti/print show-ids
terraform import routeros_interface_bridge_msti.servers "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_interface_bridge_msti.servers "identifier=1"
