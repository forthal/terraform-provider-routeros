terraform import routeros_ip_ipsec_profile.test "name=test-profile"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/ipsec/profile get [print show-ids]]
terraform import routeros_ip_ipsec_profile.test "*3"
