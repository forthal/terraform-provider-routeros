terraform import routeros_ip_hotspot.test "name=server-1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/hotspot get [print show-ids]]
terraform import routeros_ip_hotspot.test "*3"
