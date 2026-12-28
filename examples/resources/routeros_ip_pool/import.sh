terraform import routeros_ip_pool.pool "name=my_ip_pool"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/pool get [print show-ids]]
terraform import routeros_ip_pool.pool "*1"
