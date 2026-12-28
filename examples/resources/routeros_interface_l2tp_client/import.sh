terraform import routeros_interface_l2tp_client.test "name=l2tp-test-out"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/l2tp-client get [print show-ids]]
terraform import routeros_interface_l2tp_client.test "*3"
