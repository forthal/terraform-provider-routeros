terraform import routeros_wifi_aaa.aaa1 "name=aaa1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/wifi/aaa get [print show-ids]]
terraform import routeros_wifi_aaa.aaa1 "*1"
