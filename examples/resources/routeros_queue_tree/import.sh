terraform import routeros_queue_tree.test "name=server"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/queue/tree get [print show-ids]]
terraform import routeros_queue_tree.test "*1000000"
