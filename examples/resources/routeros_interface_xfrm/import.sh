terraform import routeros_interface_xfrm.branch "name=xfrm-branch"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/xfrm get [print show-ids]]
terraform import routeros_interface_xfrm.branch "*1"
