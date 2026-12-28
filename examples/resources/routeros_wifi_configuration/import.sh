terraform import routeros_wifi_configuration.configuration1 "name=configuration1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/wifi/configuration get [print show-ids]]
terraform import routeros_wifi_configuration.configuration1 "*1"
