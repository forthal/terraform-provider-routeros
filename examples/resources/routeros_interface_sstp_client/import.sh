terraform import routeros_interface_sstp_client.office "name=sstp-office"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/sstp-client get [print show-ids]]
terraform import routeros_interface_sstp_client.office "*1"
