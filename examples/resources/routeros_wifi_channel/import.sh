terraform import routeros_wifi_channel.channel1 "name=1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/wifi/channel get [print show-ids]]
terraform import routeros_wifi_channel.channel1 "*1"
