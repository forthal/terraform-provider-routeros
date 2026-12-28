terraform import routeros_interface_wireless_security_profiles.test "name=test-profile"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/wireless/security-profiles get [print show-ids]]
terraform import routeros_interface_wireless_security_profiles.test "*3"
