terraform import routeros_interface_l2tp_server_binding.branch "name=l2tp-branch"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/l2tp-server get [print show-ids]]
terraform import routeros_interface_l2tp_server_binding.branch "*1"
