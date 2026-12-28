terraform import routeros_ip_hotspot_service_port.test "name=ftp"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/hotspot/service-port get [print show-ids]]
terraform import routeros_ip_hotspot_service_port.test "*1"
