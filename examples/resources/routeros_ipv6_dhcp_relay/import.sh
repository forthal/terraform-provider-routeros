terraform import routeros_ipv6_dhcp_relay.lan "name=lan"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ipv6/dhcp-relay get [print show-ids]]
terraform import routeros_ipv6_dhcp_relay.lan "*1"
