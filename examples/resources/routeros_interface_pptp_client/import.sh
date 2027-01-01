terraform import routeros_interface_pptp_client.old_office "name=pptp-old-office"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/pptp-client get [print show-ids]]
terraform import routeros_interface_pptp_client.old_office "*1"
