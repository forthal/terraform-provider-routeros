terraform import routeros_ip_vrf.test_vrf_a "name=vrf_1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/vrf get [print show-ids]]
terraform import routeros_ip_vrf.test_vrf_a "*1"
