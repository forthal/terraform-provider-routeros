terraform import routeros_ip_socks_users.admin "name=admin"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/socks/users get [print show-ids]]
terraform import routeros_ip_socks_users.admin "*1"
