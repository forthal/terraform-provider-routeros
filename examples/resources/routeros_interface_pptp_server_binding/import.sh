terraform import routeros_interface_pptp_server_binding.branch "name=pptp-branch"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/pptp-server get [print show-ids]]
terraform import routeros_interface_pptp_server_binding.branch "*1"
