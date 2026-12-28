#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/tool/traffic-monitor get [print show-ids]]
terraform import routeros_tool_traffic_monitor.uplink "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_tool_traffic_monitor.uplink "name=uplink-busy"
