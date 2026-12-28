terraform import routeros_queue_simple.test "name=server"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/queue/simple get [print show-ids]]
terraform import routeros_queue_simple.test "*3"
