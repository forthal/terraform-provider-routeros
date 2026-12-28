terraform import routeros_capsman_configuration.test_configuration_2 "name=test_configuration_name"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/caps-man/configuration get [print show-ids]]
terraform import routeros_capsman_configuration.test_configuration_2 "*1"
