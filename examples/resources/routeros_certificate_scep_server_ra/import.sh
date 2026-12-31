terraform import routeros_certificate_scep_server_ra.ra "name=ra"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/certificate/scep-server/ra get [print show-ids]]
terraform import routeros_certificate_scep_server_ra.ra "*1"
