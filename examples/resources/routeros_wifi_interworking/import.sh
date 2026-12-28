terraform import routeros_wifi_interworking.interworking1 "name=interworking1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/wifi/interworking get [print show-ids]]
terraform import routeros_wifi_interworking.interworking1 "*1"
