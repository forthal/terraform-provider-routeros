terraform import routeros_iot_mqtt_brokers.home "name=home"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/iot/mqtt/brokers get [print show-ids]]
terraform import routeros_iot_mqtt_brokers.home "*1"
