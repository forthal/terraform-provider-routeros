terraform import routeros_capsman_channel.test_channel "name=test_channel"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/caps-man/channel get [print show-ids]]
terraform import routeros_capsman_channel.test_channel "*1"
