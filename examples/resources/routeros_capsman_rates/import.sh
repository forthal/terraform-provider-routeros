terraform import routeros_capsman_rates.test_rates "name=test_rates"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/caps-man/rates get [print show-ids]]
terraform import routeros_capsman_rates.test_rates "*1"
