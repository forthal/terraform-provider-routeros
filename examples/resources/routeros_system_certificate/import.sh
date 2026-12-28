terraform import routeros_system_certificate.client_crt "name=Client-Certificate"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/certificate get [print show-ids]]
terraform import routeros_system_certificate.client_crt "*9D"
#If you plan to manipulate the certificate requiring signing, you need to correctly fill in the sign{} section.
#Changes in the sign{} section will not cause changes in the certificate. It's not a bug, it's a feature!
