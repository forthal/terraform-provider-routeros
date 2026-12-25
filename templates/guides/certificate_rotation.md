# Certificate rotation

Original [issue](https://github.com/terraform-routeros/terraform-provider-routeros/issues/584)

## Example
```terraform
resource "tls_private_key" "ca_key" {
  algorithm = "RSA"
}

resource "tls_self_signed_cert" "ca_cert" {
  subject {
    common_name  = "testCA"
    organization = "test"
  }

  private_key_pem       = tls_private_key.ca_key.private_key_pem
  allowed_uses          = ["digital_signature", "cert_signing", "crl_signing"]
  validity_period_hours = 24 * 365 * 5
  is_ca_certificate     = true
}

resource "tls_private_key" "server_key" {
  algorithm = "RSA"
}

resource "tls_cert_request" "server_csr" {
  private_key_pem = tls_private_key.server_key.private_key_pem
  subject {
    common_name  = "mikrotik.example.com"
    organization = "test"
  }
}

resource "tls_locally_signed_cert" "server_cert" {
  cert_request_pem   = tls_cert_request.server_csr.cert_request_pem
  ca_private_key_pem = tls_private_key.ca_key.private_key_pem
  ca_cert_pem        = tls_self_signed_cert.ca_cert.cert_pem

  validity_period_hours = 12

  allowed_uses = [
    "key_encipherment",
    "digital_signature",
    "server_auth",
  ]
}

output "cert_serial_number_expected" {
  value = format("%x", tls_locally_signed_cert.server_cert.id)
}

resource "routeros_file" "server_key" {
  name     = "server.key"
  contents = tls_private_key.server_key.private_key_pem
}

resource "routeros_file" "server_cert" {
  name     = "server.crt"
  contents = tls_locally_signed_cert.server_cert.cert_pem
}

resource "routeros_system_certificate" "server_cert" {
  name = "server"
  common_name = tls_cert_request.server_csr.subject[0].common_name
  import {
    cert_file_name = routeros_file.server_cert.name
    key_file_name = routeros_file.server_key.name
  }
  depends_on = [routeros_file.server_cert, routeros_file.server_key]
  lifecycle {
    replace_triggered_by = [
      tls_locally_signed_cert.server_cert.cert_pem
    ]
  }
}

output "cert_serial_nubmer_on_device" {
  value = routeros_system_certificate.server_cert.serial_number
}
```

## Services that use the certificate

In the example above the new certificate has the `name` of the old one. Terraform then sees no change in a service that uses it, and RouterOS leaves the service with the old certificate. Run `terraform apply` a second time: the plan shows the service as changed, and gives it the new certificate. This is so for every certificate that is replaced under the same `name`, whether imported or signed on the router.

If each certificate has a `name` of its own, one apply is enough. With `create_before_destroy` the service gets the new certificate before the old one is removed or revoked:

```terraform
resource "routeros_system_certificate" "server_cert" {
  name        = "server-${substr(sha256(tls_locally_signed_cert.server_cert.cert_pem), 0, 8)}"
  common_name = tls_cert_request.server_csr.subject[0].common_name
  import {
    cert_file_content = tls_locally_signed_cert.server_cert.cert_pem
    key_file_content  = tls_private_key.server_key.private_key_pem
  }
  lifecycle {
    create_before_destroy = true
  }
}
```

## Certificates of a CA

A CA that is replaced under the same `name` leaves the certificates that it issued behind:

- An intermediate CA is revoked. Its certificates keep the revoked CA, and no plan shows this.
- A self-signed CA is removed, and RouterOS removes its certificates with it. The next apply creates them again.

With `replace_triggered_by` the same apply replaces them, too:

```terraform
resource "routeros_system_certificate" "root_ca" {
  name        = "root-ca"
  common_name = "root-ca"
  key_usage   = ["key-cert-sign", "crl-sign"]
  sign {}
}

resource "routeros_system_certificate" "server_ca" {
  name        = "server-ca"
  common_name = "server-ca"
  key_usage   = ["key-cert-sign", "crl-sign"]
  sign {
    ca = routeros_system_certificate.root_ca.name
  }
  lifecycle {
    replace_triggered_by = [routeros_system_certificate.root_ca.id]
  }
}

resource "routeros_system_certificate" "server" {
  name        = "server"
  common_name = "server.example"
  key_usage   = ["digital-signature", "key-encipherment", "tls-server"]
  sign {
    ca = routeros_system_certificate.server_ca.name
  }
  lifecycle {
    replace_triggered_by = [routeros_system_certificate.server_ca.id]
  }
}
```

Two other ways:

- After the replacement of the CA, replace its certificates by hand: `terraform apply -replace=routeros_system_certificate.server`.
- Give the CA a new `name`, and set `create_before_destroy` in its `lifecycle` block. The certificates have another `ca` then, so the same apply replaces them.

In each case a service that uses one of the certificates needs the second apply, as above.
