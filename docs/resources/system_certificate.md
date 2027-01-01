# routeros_system_certificate (Resource)


Certificate resource management consists of two independent processes:
* key creation and certificate signing request (`key` + `csr`)
* certificate signing by the issuer (`crt`)

For a complete certificate creation cycle, both of the above steps must be performed. In this case the `sign {}` block must be specified in the configuration.

RouterOS can answer the command to sign before the certificate is signed, and until then nothing on the router takes the certificate. With `sign {}` the provider therefore waits until the certificate has a `fingerprint`:

- The apply fails if the certificate is not signed within `create` of the `timeouts` block, 20 minutes by default, if the router cannot be reached for 3 minutes while the provider waits, or if Terraform is interrupted before it is signed. The certificate stays on the router, tainted in the state.
- If the router has signed it in the meantime, `terraform untaint` keeps it. If not, the next apply replaces it, and a destroy removes it. RouterOS refuses both while it still signs.
- A large RSA key takes long, on a slow router above all. If the signature takes longer than a request may (`rest_timeout` of the provider, and 60 seconds over REST), the provider waits as above. If the router is not signing then, because it dropped the command or restarted, the provider sends the command again.
- Over REST the router signs one certificate at a time, and answers no other request while it signs. If a signature takes longer than a request may, other resources in the same apply, other certificates included, can fail with `context deadline exceeded`. For large keys use the API (`apis://`), or run `terraform apply -parallelism=1`, or sign each large key in an apply of its own.

After the replacement of a certificate under the same `name`, run `terraform apply` again: services that use it get the new one only then. With a new `name` and `create_before_destroy` one apply is enough. The guide [Certificate rotation](https://registry.terraform.io/providers/forthal/routeros/latest/docs/guides/certificate_rotation) has examples, also for the certificates of a CA that is replaced.

A certificate that a CA of the router issued, with `ca` in `sign {}` or imported, is not removed when it is replaced or destroyed, but revoked. Terraform shows a warning then:

- The provider renames it to `<name>-revoked-<serial number>`, so that a new certificate can have its name. Services that use it go on using it.
- It stays on the router until its CA is removed. Do not remove it there: the CRL of its CA would no longer list it, and RouterOS refuses this for a CA with `ca_crl_host`.
- If it is a CA itself, the certificates that it issued keep the revoked CA after its replacement under the same `name`, and no plan shows this: replace them, too.
- If a revoked certificate has the name of a new one, for example one that an older release of the provider left, the apply fails and says so. The provider changes nothing that is not in its state: rename the revoked certificate on the router, or choose another `name`.

With `sign_via_scep {}` the provider does not wait, as the server may need a manual approval. The apply also works if the server does not answer. Until the certificate is issued, `fingerprint` is not set, and a resource that uses the certificate can fail; `status` shows what the SCEP client does.

If you need to import the current state of the certificate resource, then do not specify the `sign{}` block.

Importing an external certificate is also done without specifying the `sign{}` block, because the certificate should have already been signed by the issuer at this step.

The `import {}` block imports one certificate, under a `name` that no certificate on the router has yet:

- RouterOS gives all certificates of a file the same name, so the file must not have more than one that the router does not have yet. The file of the key must not bring other certificates either.
- RouterOS does not import a certificate that it already has, under any name. That is an error, too.
- A certificate in `cert_file_content` whose PEM text is indented, damaged or commented out is an error, also if the others in it are correct: RouterOS would skip it and import only those. The same goes for one that starts with `BEGIN TRUSTED CERTIFICATE` or `BEGIN X509 CERTIFICATE`; `openssl x509` writes it with the right header. The provider cannot check this for `cert_file_name`.
- A key that RouterOS skips is an error: the passphrase is wrong, the key belongs to another certificate, or its PEM text is damaged or indented, for example in a `<<EOT` heredoc (`<<-EOT` removes the indentation).
- The provider cannot look into the file of `cert_file_name`. If it has a chain, and the router has the certificate but not its issuer, RouterOS gives the `name` to the issuer, and a key goes to the certificate that was there before. Use a file with only the certificate, or `cert_file_content`, where this is an error before anything is sent.
- The provider imports the certificate first, sets `trust_store` and `trusted`, and then imports the key. If something fails after the import of the certificate, the certificate stays on the router, tainted in the state, and the next apply replaces it.
- If the connection breaks during the import and does not come back in time, or the provider cannot be certain that a certificate is the one of `cert_file_name`, the certificate stays on the router outside the state. The next apply then says that the name is taken: delete the certificate on the router, if nothing uses it.

---

## Example Usage
```terraform
resource "routeros_system_certificate" "root_ca" {
  name        = "Test-Root-CA"
  common_name = "RootCA"
  key_usage   = ["key-cert-sign", "crl-sign"]
  trusted     = true
  # Sign Root CA.
  sign {
  }
}

# digitalSignature: Used for entity and data origin authentication with integrity.
# keyEncipherment:  Used to encrypt symmetric key, which is then transferred to target.
# keyAgreement:     Enables use of key agreement to establish symmetric key with target. 

resource "routeros_system_certificate" "server_crt" {
  name        = "Server-Certificate"
  common_name = "server.crt"
  #  KUs: igitalSignature, keyEncipherment or keyAgreement
  key_usage = ["digital-signature", "key-encipherment", "tls-server"]
  sign {
    ca = routeros_system_certificate.root_ca.name
  }
}

resource "routeros_system_certificate" "client_crt" {
  name        = "Client-Certificate"
  common_name = "client.crt"
  key_size    = "prime256v1"
  #  KUs: digitalSignature and/or keyAgreement
  key_usage = ["digital-signature", "key-agreement", "tls-client"]
  sign {
    ca = routeros_system_certificate.root_ca.name
  }
}

resource "routeros_system_certificate" "unsigned_crt" {
  name             = "Unsigned-Certificate"
  common_name      = "unsigned.crt"
  key_size         = "1024"
  subject_alt_name = ["DNS:router.lan", "DNS:myrouter.lan", "IP:192.168.88.1"]
}

resource "routeros_system_certificate" "scep_client" {
  name        = "SCEP-Client"
  common_name = "scep-client.crt"
  key_usage   = ["digital-signature", "key-agreement", "tls-client"]

  sign_via_scep {
    scep_url = "http://scep.server/scep/test"
  }
}

#  Import certificate
data "routeros_x509" "cert" {
  data = <<EOT
	-----BEGIN CERTIFICATE-----
	MIIBlTCCATugAwIBAgIINLsws71B5zIwCgYIKoZIzj0EAwIwHzEdMBsGA1UEAwwU
	RXh0ZXJuYWwgQ2VydGlmaWNhdGUwHhcNMjQwNTE3MjEyOTUzWhcNMjUwNTE3MjEy
	OTUzWjAfMR0wGwYDVQQDDBRFeHRlcm5hbCBDZXJ0aWZpY2F0ZTBZMBMGByqGSM49
	AgEGCCqGSM49AwEHA0IABKE1g0Qj4ujIold9tklu2z4BUu/K7xDFF5YmedtOfJyM
	1/80APNboqn71y4m4XNE1JNtQuR2bSZPHVrzODkR16ujYTBfMA8GA1UdEwEB/wQF
	MAMBAf8wDgYDVR0PAQH/BAQDAgG2MB0GA1UdJQQWMBQGCCsGAQUFBwMBBggrBgEF
	BQcDAjAdBgNVHQ4EFgQUNXd5bvluIV9YAhGc5yMHc6OzXpMwCgYIKoZIzj0EAwID
	SAAwRQIhAODte/qS6CE30cvnQpxP/ObWBPIPZnHtkFHIIC1AOSXwAiBGCGQE+aJY
	W72Rw0Y1ckvlt6sU0urkzGuj5wxVF/gSYA==
	-----END CERTIFICATE-----
EOT
}
resource "routeros_system_certificate" "external" {
  name        = "external.crt"
  common_name = data.routeros_x509.cert.common_name
  import {
    cert_file_content = data.routeros_x509.cert.pem
    key_file_content  = <<EOT
-----BEGIN ENCRYPTED PRIVATE KEY-----
MIHeMEkGCSqGSIb3DQEFDTA8MBsGCSqGSIb3DQEFDDAOBAiy/wEW6/MglgICCAAw
HQYJYIZIAWUDBAEqBBD6v8dLA2FjPn62Xz57pcu9BIGQhclivPw1eC2b14ea58Tw
nzDdbYN6/yUiMqapW2xZaT7ZFnbEai4n9/utgtEDnfKHlZvZj2kRhvYoWrvTkt/W
1mkd5d/runsn+B5GO+CMHFHh4t41WMpZysmg+iP8FiiehOQEsWyEZFaedxfYYtSL
Sk+abxJ+NMQoh+S5d73niu1CO8uqQjOd8BoSOurURsOh
-----END ENCRYPTED PRIVATE KEY-----
EOT
    passphrase        = "11111111"
  }
}
```

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `common_name` (String) Common Name (e.g. server FQDN or YOUR name).
- `name` (String) Name of the certificate. Name can be edited.

### Optional

- `copy_from` (String) Removing the line deletes the object and creates it again without the attribute.
- `country` (String) Country Name (2 letter code). Removing the line changes nothing on the router.
- `days_valid` (Number) Certificate lifetime. Removing the line changes nothing on the router.
- `import` (Block Set, Max: 1) (see [below for nested schema](#nestedblock--import))
- `key_size` (String) Removing the line changes nothing on the router.
- `key_usage` (Set of String) Detailed key usage descriptions can be found in RFC 5280. Removing the line changes nothing on the router.
- `locality` (String) Locality Name (eg, city). Removing the line changes nothing on the router.
- `organization` (String) Organizational Unit Name (eg, section). Removing the line changes nothing on the router.
- `sign` (Block Set) Signs the certificate on the router. The provider waits until it is signed, up to `create` of the `timeouts` block. (see [below for nested schema](#nestedblock--sign))
- `sign_via_scep` (Block Set) Requests the certificate from a SCEP server. The provider does not wait for it: the server may need a manual approval. (see [below for nested schema](#nestedblock--sign_via_scep))
- `state` (String) State or Province Name (full name). Removing the line changes nothing on the router.
- `subject_alt_name` (Set of String) SANs (subject alternative names), for example `DNS:router.example` or `IP:192.0.2.1`. Removing the line changes nothing on the router.
- `timeouts` (Block, Optional) (see [below for nested schema](#nestedblock--timeouts))
- `trust_store` (Set of String) Components that trust the certificate, or `all`. Removing the line changes nothing on the router.
- `trusted` (Boolean) If set to yes certificate is included 'in trusted certificate chain'. Removing the line changes nothing on the router.
- `unit` (String) Organizational Unit Name (eg, section). Removing the line changes nothing on the router.

### Read-Only

- `akid` (String) Authority Key Identifier.
- `authority` (String)
- `ca` (String)
- `ca_crl_host` (String)
- `ca_fingerprint` (String)
- `challenge_password` (String, Sensitive) A challenge password for scep client.
- `crl` (String)
- `digest_algorithm` (Boolean)
- `dsa` (Boolean)
- `expired` (Boolean) Set to true if certificate is expired.
- `expires_after` (String)
- `fingerprint` (String)
- `id` (String) The ID of this resource.
- `invalid_after` (String) The date after which certificate wil be invalid.
- `invalid_before` (String) The date before which certificate is invalid.
- `issued` (String)
- `issuer` (String)
- `key_type` (String)
- `private_key` (Boolean)
- `req_fingerprint` (String)
- `revoked` (String)
- `scep_url` (String, Sensitive) URL of the SCEP server the certificate comes from. Terraform always hides it: it repeats `scep_url` of `sign_via_scep`, which may come from a sensitive variable.
- `serial_number` (String)
- `skid` (String) Subject Key Identifier.
- `smart_card_key` (String)
- `status` (String) Shows current status of scep client.

<a id="nestedblock--import"></a>
### Nested Schema for `import`

Optional:

- `cert_file_content` (String, Sensitive) Certificate in PEM format. Terraform hides it, as the text may also hold the private key. The provider writes it to a temporary file on the router, and removes the file after the import, also after one that failed. If it cannot, Terraform shows the name of the file.
- `cert_file_name` (String) Certificate file name that will be imported. RouterOS deletes the file once it is imported, so a `routeros_file` that created it is planned for creation again; `cert_file_content` avoids that. After a failed import the file stays on the router. The file should have only the certificate, without its issuers: the provider cannot look into it.
- `key_file_content` (String, Sensitive) Key in PEM format. The provider writes it to a temporary file on the router, and removes the file after the import, also after one that failed. If it cannot, Terraform shows the name of the file.
- `key_file_name` (String) Key file name that will be imported. RouterOS deletes the file once it is imported, so a `routeros_file` that created it is planned for creation again; `key_file_content` avoids that. After a failed import the file stays on the router.
- `passphrase` (String, Sensitive) File passphrase if there is such.


<a id="nestedblock--sign"></a>
### Nested Schema for `sign`

Optional:

- `ca` (String) Which CA to use if signing issued certificates.
- `ca_crl_host` (String) CRL host if issuing CA certificate.


<a id="nestedblock--sign_via_scep"></a>
### Nested Schema for `sign_via_scep`

Required:

- `scep_url` (String) HTTP URL to the SCEP server.

Optional:

- `ca_identity` (String) SCEP CA identity.
- `challenge_password` (String, Sensitive) A challenge password.
- `on_smart_card` (Boolean) Whether to store a private key on smart card if hardware supports it.
- `refresh` (Boolean) Check certificate expiration and refresh it if expired.


<a id="nestedblock--timeouts"></a>
### Nested Schema for `timeouts`

Optional:

- `create` (String)

## Import
An `import` block works in Terraform 1.5 and newer, and in OpenTofu 1.6 and newer:
```terraform
import {
  to = routeros_system_certificate.client_crt
  id = "name=Client-Certificate"
}
```

The command does the same:
```shell
terraform import routeros_system_certificate.client_crt "name=Client-Certificate"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/certificate get [print show-ids]]
terraform import routeros_system_certificate.client_crt "*9D"
#If you plan to manipulate the certificate requiring signing, you need to correctly fill in the sign{} section.
#Changes in the sign{} section will not cause changes in the certificate. It's not a bug, it's a feature!
```

The import fails if the ID fits no item, or more than one.
