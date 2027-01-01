terraform import routeros_mpls_traffic_eng_tunnel.r4 "name=te-r4"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/mpls/traffic-eng/tunnel get [print show-ids]]
terraform import routeros_mpls_traffic_eng_tunnel.r4 "*1"
