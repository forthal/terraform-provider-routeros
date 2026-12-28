terraform import routeros_interface_bridge.bridge "name=bridge"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/bridge get [print show-ids]]
terraform import routeros_interface_bridge.bridge "*1"
