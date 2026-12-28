terraform import routeros_ip_firewall_service_port.sip "name=sip"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/firewall/service-port get [print show-ids]]
terraform import routeros_ip_firewall_service_port.sip "*5"
