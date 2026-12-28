terraform import routeros_tool_traffic_monitor.uplink "name=uplink-busy"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/tool/traffic-monitor get [print show-ids]]
terraform import routeros_tool_traffic_monitor.uplink "*1"
