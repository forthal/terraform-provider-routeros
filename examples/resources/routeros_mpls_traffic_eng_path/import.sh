terraform import routeros_mpls_traffic_eng_path.dynamic "name=dynamic"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/mpls/traffic-eng/path get [print show-ids]]
terraform import routeros_mpls_traffic_eng_path.dynamic "*1"
