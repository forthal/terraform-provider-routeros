terraform import routeros_interface_vxlan.test "name=vxlan1-test"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/vxlan get [print show-ids]]
terraform import routeros_interface_vxlan.test "*3"
