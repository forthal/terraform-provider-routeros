terraform import routeros_ppp_secret.test "name=user-test"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ppp/secret get [print show-ids]]
terraform import routeros_ppp_secret.test "*1"
