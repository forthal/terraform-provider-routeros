terraform import routeros_capsman_security.test_security "name=test_security"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/caps-man/security get [print show-ids]]
terraform import routeros_capsman_security.test_security "*1"
