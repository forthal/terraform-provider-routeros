terraform import routeros_ip_dhcp_server_option.jumbo_frame_opt "name=jumbo-mtu-opt"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/dhcp-server/option get [print show-ids]]
terraform import routeros_ip_dhcp_server_option.jumbo_frame_opt "*1"
