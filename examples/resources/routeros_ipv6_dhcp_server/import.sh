terraform import routeros_ipv6_dhcp_server.test "name=test-dhcpv6"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ipv6/dhcp-server get [print show-ids]]
terraform import routeros_ipv6_dhcp_server.test "*3"
