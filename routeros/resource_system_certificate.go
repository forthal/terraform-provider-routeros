package routeros

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-uuid"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*1",
    "akid": "",
    "authority": "true",
    "common-name": "MyRouter",
    "crl": "false",
    "days-valid": "3650",
    "digest-algorithm": "sha256",
    "expires-after": "519w4d15h28m25s",
    "fingerprint": "ad9b324e93dee5135d2f6292480b78a5e00ae7ab44bf082b10cb1947993793c7",
    "invalid-after": "mar/10/2033 17:57:09",
    "invalid-before": "mar/13/2023 17:57:09",
    "key-size": "2048",
    "key-type": "rsa",
    "key-usage": "key-cert-sign,crl-sign",
    "name": "root-cert",
    "private-key": "true",
    "serial-number": "21B9F571B54195D3",
    "skid": "c90ec1a6d381b97bfa6b2c2c5c3ee81cf80ea729",
    "smart-card-key": "false",
    "subject-alt-name": "",
    "trusted": "true"
  }
*/

// https://help.mikrotik.com/docs/display/ROS/Certificates
// https://wiki.mikrotik.com/wiki/Manual:System/Certificates
func ResourceSystemCertificate() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/certificate"),
		MetaId:           PropId(Id),
		MetaSkipFields:   PropSkipFields("import", "sign", "sign_via_scep", "cert_file_content", "key_file_content"),

		"authority": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"akid": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Authority Key Identifier.",
		},
		"ca": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"ca_crl_host": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"ca_fingerprint": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"challenge_password": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "A challenge password for scep client.",
		},
		"common_name": {
			Type:             schema.TypeString,
			Required:         true,
			ForceNew:         true,
			Description:      "Common Name (e.g. server FQDN or YOUR name).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"copy_from": {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Description: "",
		},
		"country": {
			Type:             schema.TypeString,
			Optional:         true,
			ForceNew:         true,
			Description:      "Country Name (2 letter code).",
			ValidateFunc:     validation.StringLenBetween(2, 2),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"crl": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"days_valid": {
			Type:             schema.TypeInt,
			Optional:         true,
			ForceNew:         true,
			Description:      "Certificate lifetime.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"dsa": {
			Type:     schema.TypeBool,
			Computed: true,
		},
		"digest_algorithm": {
			Type:     schema.TypeBool,
			Computed: true,
		},
		"expired": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Set to true if certificate is expired.",
		},
		"expires_after": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"fingerprint": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"import": {
			Type:          schema.TypeSet,
			Optional:      true,
			ForceNew:      true,
			ConflictsWith: []string{"sign", "sign_via_scep"},
			MaxItems:      1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"cert_file_content": {
						Type:      schema.TypeString,
						Optional:  true,
						Sensitive: true,
						ForceNew:  true,
						Description: "Certificate in PEM format. Terraform hides it, as the text may also hold the " +
							"private key. The provider writes it to a temporary file on the router, and removes the file " +
							"after the import, also after one that failed. If it cannot, Terraform shows the name of the file.",
					},
					"cert_file_name": {
						Type:     schema.TypeString,
						Optional: true,
						ForceNew: true,
						Description: "Certificate file name that will be imported. RouterOS deletes the file once it is " +
							"imported, so a `routeros_file` that created it is planned for creation again; " +
							"`cert_file_content` avoids that. After a failed import the file stays on the router. The file " +
							"should have only the certificate, without its issuers: the provider cannot look into it.",
					},
					"key_file_content": {
						Type:      schema.TypeString,
						Optional:  true,
						Sensitive: true,
						ForceNew:  true,
						Description: "Key in PEM format. The provider writes it to a temporary file on the router, and " +
							"removes the file after the import, also after one that failed. If it cannot, Terraform shows " +
							"the name of the file.",
					},
					"key_file_name": {
						Type:     schema.TypeString,
						Optional: true,
						ForceNew: true,
						Description: "Key file name that will be imported. RouterOS deletes the file once it is " +
							"imported, so a `routeros_file` that created it is planned for creation again; " +
							"`key_file_content` avoids that. After a failed import the file stays on the router.",
					},
					"passphrase": {
						Type:        schema.TypeString,
						Optional:    true,
						Sensitive:   true,
						Description: "File passphrase if there is such.",
					},
				},
			},
		},
		"invalid_after": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date after which certificate wil be invalid.",
		},
		"invalid_before": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date before which certificate is invalid.",
		},
		"issued": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"issuer": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"key_type": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"key_size": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true,
			ForceNew: true,
			ValidateFunc: validation.StringInSlice([]string{"1024", "1536", "2048", "4096", "8192",
				"prime256v1", "secp384r1", "secp521r1", "secp256r1"}, false),
			DiffSuppressFunc: sameCurve,
		},
		"key_usage": {
			Type:        schema.TypeSet,
			Optional:    true,
			ForceNew:    true,
			Description: "Detailed key usage descriptions can be found in RFC 5280.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
				ValidateFunc: validation.StringInSlice(
					[]string{
						"digital-signature",
						"content-commitment",
						"key-encipherment",
						"data-encipherment",
						"key-agreement",
						"key-cert-sign",
						"crl-sign",
						"encipher-only",
						"decipher-only",
						"dvcs",
						"server-gated-crypto",
						"ocsp-sign",
						"timestamp",
						"ipsec-user",
						"ipsec-tunnel",
						"ipsec-end-system",
						"email-protect",
						"code-sign",
						"tls-server",
						"tls-client",
					}, false)},
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"locality": {
			Type:             schema.TypeString,
			Optional:         true,
			ForceNew:         true,
			Description:      "Locality Name (eg, city).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyName: PropName("Name of the certificate. Name can be edited."),
		"organization": {
			Type:             schema.TypeString,
			Optional:         true,
			ForceNew:         true,
			Description:      "Organizational Unit Name (eg, section)",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"private_key": {
			Type:     schema.TypeBool,
			Computed: true,
		},
		"req_fingerprint": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"revoked": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"scep_url": {
			Type:      schema.TypeString,
			Computed:  true,
			Sensitive: true,
			Description: "URL of the SCEP server the certificate comes from. Terraform always hides it: it repeats " +
				"`scep_url` of `sign_via_scep`, which may come from a sensitive variable.",
		},
		"serial_number": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"sign": {
			Type:          schema.TypeSet,
			Optional:      true,
			ForceNew:      true,
			ConflictsWith: []string{"sign_via_scep"},
			Description: "Signs the certificate on the router. The provider waits until it is signed, up to `create` of " +
				"the `timeouts` block.",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"ca": {
						Type:        schema.TypeString,
						Optional:    true,
						ForceNew:    true,
						Description: "Which CA to use if signing issued certificates.",
					},
					"ca_crl_host": {
						Type:        schema.TypeString,
						Optional:    true,
						ForceNew:    true,
						Description: "CRL host if issuing CA certificate.",
					},
					// "ca_on_smart_card": {
					// 	Type:        schema.TypeString,
					// 	Optional:    true,
					// 	Description: "",
					// },
					// We do not change the name of the certificate after signing so that there is non empty plan.
					// "name": {
					// 	Type:        schema.TypeString,
					// 	Optional:    true,
					// 	Description: "What name to assign to issued certificate.",
					// },
				},
			},
		},
		"sign_via_scep": {
			Type:          schema.TypeSet,
			Optional:      true,
			ForceNew:      true,
			ConflictsWith: []string{"sign"},
			Description: "Requests the certificate from a SCEP server. The provider does not wait for it: the server may " +
				"need a manual approval.",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"scep_url": {
						Type:         schema.TypeString,
						Required:     true,
						ForceNew:     true,
						ValidateFunc: ValidationHttpUrl,
						Description:  "HTTP URL to the SCEP server.",
					},
					"challenge_password": {
						Type:        schema.TypeString,
						Optional:    true,
						Sensitive:   true,
						ForceNew:    true,
						Description: "A challenge password.",
					},
					"ca_identity": {
						Type:        schema.TypeString,
						Optional:    true,
						ForceNew:    true,
						Description: "SCEP CA identity.",
					},
					"on_smart_card": {
						Type:        schema.TypeBool,
						Optional:    true,
						ForceNew:    true,
						Description: "Whether to store a private key on smart card if hardware supports it.",
					},
					"refresh": {
						Type:        schema.TypeBool,
						Optional:    true,
						Default:     true,
						ForceNew:    true,
						Description: "Check certificate expiration and refresh it if expired.",
					},
				},
			},
		},
		"skid": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Subject Key Identifier.",
		},
		"smart_card_key": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"state": {
			Type:             schema.TypeString,
			Optional:         true,
			ForceNew:         true,
			Description:      "State or Province Name (full name).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"status": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Shows current status of scep client.",
		},
		"subject_alt_name": {
			Type:             schema.TypeSet,
			Optional:         true,
			ForceNew:         true,
			Elem:             ListElem(),
			Description:      "SANs (subject alternative names), for example `DNS:router.example` or `IP:192.0.2.1`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"trust_store": {
			Type:             schema.TypeSet,
			Optional:         true,
			MinItems:         1, // RouterOS keeps no empty value
			Elem:             ListElem("all", "api", "capsman", "container", "dns", "dot1x", "email", "fetch", "ipsec", "logging", "lora", "mqtt", "netwatch", "openflow", "ovpn", "radius", "reverse-proxy", "sstp", "tr069", "userman", "wiliot", "wpa-eap", "www"),
			Description:      "Components that trust the certificate, or `all`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"trusted": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "If set to yes certificate is included 'in trusted certificate chain'.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"unit": {
			Type:             schema.TypeString,
			Optional:         true,
			ForceNew:         true,
			Description:      "Organizational Unit Name (eg, section).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	certImport := func(ctx context.Context, attrBlock any, d *schema.ResourceData, m interface{}) (diags diag.Diagnostics) {
		certName := d.Get(KeyName).(string)
		path := resSchema[MetaResourcePath].Default.(string)

		bl := attrBlock.(*schema.Set).List()[0].(map[string]interface{})
		for _, file := range []string{"cert_file", "key_file"} {
			if bl[file+"_content"].(string) != "" && bl[file+"_name"].(string) != "" {
				return diag.Errorf("%q: conflicts with %s", file+"_content", file+"_name")
			}
		}

		// Two resources with the same name: the second one finds the name taken, instead of the certificate of the
		// first one among the new ones.
		certImportMu.Lock()
		defer certImportMu.Unlock()
		// Interrupted while it waited: the key does not go to the router any more.
		if err := ctx.Err(); err != nil {
			return diag.FromErr(err)
		}

		var resUrl = &URL{Path: path}
		if m.(Client).GetTransport() == TransportREST {
			resUrl.Path += "/import"
		}

		// importFile imports the certificate or the key, from a temporary file if the configuration has the
		// content. RouterOS deletes a file it has imported (upstream issue 660), and leaves it when the import
		// fails. The content may be a private key, so the file is removed whatever happens. The result says how many
		// certificates RouterOS took from the file, or "" without a reply that has the number.
		importFile := func(file string) (imported string, diags diag.Diagnostics) {
			name := bl[file+"_name"].(string)
			if content := bl[file+"_content"].(string); content != "" {
				var err error
				if name, err = uuid.GenerateUUID(); err != nil {
					return "", diag.FromErr(err)
				}

				// Before the file is created: a request that fails may have created it.
				defer func() {
					if err := fileRemoveTemporary(ctx, name, diags.HasError(), m.(Client)); err != nil {
						diags = append(diags, temporaryFileLeft(name, file+"_content", err, diags.HasError()))
					}
				}()
				if _, diags := fileCreate(ctx, name, content, m); diags.HasError() {
					return "", diags
				}
				ColorizedDebug(ctx, fmt.Sprintf("%s_content has been placed on file '%v'", file, name))
			}

			params := MikrotikItem{KeyName: certName, "file-name": name}
			if passwd, ok := bl["passphrase"]; ok {
				params["passphrase"] = passwd.(string)
			}
			reply := MikrotikItem{}
			if err := m.(Client).SendRequest(crudImport, resUrl, params, &reply); err != nil {
				return "", diag.FromErr(err)
			}
			return reply["certificates-imported"], nil
		}

		c := m.(Client)
		before, err := certificates(c)
		if err != nil {
			return diag.FromErr(err)
		}
		// Another client, or another Terraform, can add a certificate with the name at the same time. The provider
		// takes one into the state, or changes it, only if it is known to be the one of the file: a replacement or a
		// destroy deletes what the state has. Of the content that is its fingerprint: if the reply gets lost, and
		// another client has added the same certificate with the same name, the provider takes that one, which is no
		// different. A file on the router can only be told by the reply to the import.
		keyPEM := bl["key_file_content"].(string)
		certPEM := bl["cert_file_content"].(string)
		if err := skippedCertificates(certPEM); err != nil {
			return diag.Errorf("cert_file_content %v", err)
		}
		inFile, certHasKeyBlock := readPEM(certPEM)
		// RouterOS skips a certificate that it has, such as the issuer in a chain.
		fingerprints := notOnRouter(inFile, before)
		if len(fingerprints) > 1 {
			return diag.Errorf("cert_file_content has %d certificates that are not on the router, and RouterOS would give the "+
				"name %q to all of them: import each one with its own resource", len(fingerprints), certName)
		}
		// If it has the certificate, and not the issuer, it gives the name to the issuer.
		own, err := ownCertificates(certPEM)
		if err != nil {
			return diag.Errorf("cert_file_content has more than one certificate, and the provider cannot tell which one to "+
				"import: leave only that one in it: %v", err)
		}
		fingerprint := ""
		if len(fingerprints) == 1 && slices.Contains(own, fingerprints[0]) {
			fingerprint = fingerprints[0]
			if err := keyFileHasOnlyKey(keyPEM, fingerprint, before); err != nil {
				return diag.FromErr(err)
			}
		} else if len(own) > 0 {
			for id, cert := range before {
				if cert.fingerprint == own[0] && cert.revoked {
					return diag.Errorf("the router already has this certificate, with the name %q (id %s), and it is revoked: "+
						"RouterOS does not import it again, under any name. Import a new one", cert.name, id)
				}
				if cert.fingerprint == own[0] {
					return diag.Errorf("the router already has this certificate, with the name %q (id %s), and RouterOS does "+
						"not import it again, under any name: delete it on the router, if nothing uses it", cert.name, id)
				}
			}
		}
		for id, cert := range before {
			if cert.name == certName && cert.revoked {
				return diag.Errorf("%s", revokedName(certName, id, cert.serial))
			}
			if cert.name == certName {
				return diag.Errorf("the router already has a certificate with the name %q (id %s): choose another name, or "+
					"delete it on the router, if nothing uses it. If it is the same certificate, another name does not help: "+
					"RouterOS does not import it again", certName, id)
			}
		}

		// With its id in the state, the certificate is tainted if anything fails from here on, and the next apply
		// replaces it. An import whose reply got lost can have worked, too.
		imported, diags := importFile("cert_file")
		ids, err := newCertificates(ctx, certName, fingerprint, before, diags.HasError(), c)
		switch {
		case err != nil:
			return append(diags, diag.FromErr(err)...)
		case imported == "0" || len(ids) == 0:
			if diags.HasError() {
				return diags
			}
			// RouterOS reports no error for either.
			return append(diags, diag.Errorf("RouterOS imported no certificate for the name %q: check that the file has a "+
				"certificate in PEM format, not damaged or indented, and that the router does not have the same certificate "+
				"under another name",
				certName)...)
		case fingerprint == "" && imported == "" && !diags.HasError():
			return append(diags, diag.Errorf("this release of RouterOS did not say how many certificates it took from the "+
				"file, so it is not certain that a new certificate with the name %q (id %s) is the one of the file. It may "+
				"have stayed on the router: delete it there, and use cert_file_content, which does not need the number",
				certName, strings.Join(ids, ", "))...)
		case fingerprint == "" && (imported != "1" || len(ids) > 1):
			return append(diags, diag.Errorf("the router has new certificates with the name %q (id %s), and it is not certain "+
				"that one of them is the certificate of this resource: the file has to have one certificate, and the import "+
				"a reply. The provider leaves them as they are: delete those of the file on the router", certName,
				strings.Join(ids, ", "))...)
		}
		d.SetId(ids[0])
		if diags.HasError() {
			return diags
		}

		// Before the key, so that a key that is refused does not leave a certificate that services trust.
		if item := certImportSettings(resSchema, d); len(item) > 0 {
			if _, err := UpdateItem(&ItemId{Id, d.Id()}, path, item, c); err != nil {
				return append(diags, diag.FromErr(err)...)
			}
		}

		hasKeyFile := keyPEM != "" || bl["key_file_name"].(string) != ""
		if hasKeyFile {
			if fingerprint == "" && keyPEM != "" { // now the router can tell
				after, err := certificates(c)
				if err == nil {
					err = keyFileHasOnlyKey(keyPEM, after[d.Id()].fingerprint, before)
				}
				if err != nil {
					return append(diags, diag.FromErr(err)...)
				}
			}

			imported, keyDiags := importFile("key_file")
			// RouterOS also imports certificates from the file, and gives them the name.
			if imported != "0" {
				before[d.Id()] = routerCertificate{name: certName}
				ids, err := newCertificates(ctx, certName, "", before, keyDiags.HasError(), c)
				if err != nil {
					keyDiags = append(keyDiags, diag.FromErr(err)...)
				} else if len(ids) > 0 {
					keyDiags = append(keyDiags, diag.Errorf("the router has more new certificates with the name %q (id %s), "+
						"probably of the file with the key, which has to have only the key. The provider leaves them as "+
						"they are: delete those of the file on the router", certName, strings.Join(ids, ", "))...)
				}
			}
			diags = append(diags, keyDiags...)
			if diags.HasError() {
				return diags
			}
		}
		if hasKeyFile || certHasKeyBlock {
			if err := certHasKey(d.Id(), certName, c); err != nil {
				return append(diags, diag.FromErr(err)...)
			}
		}

		return append(diags, ResourceRead(ctx, resSchema, d, m)...)
	}

	resCreate := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		var diags diag.Diagnostics
		var cmdBlock any // User config for certificate signing
		var crudMethod crudMethod
		var command string // MikroTik command to sign certificate
		var ok bool

		if _, ok = d.GetOk("import"); !ok {
			// Run DefaultCreate.
			diags = ResourceCreate(ctx, resSchema, d, m)
			if diags.HasError() {
				if d.Id() == "" {
					explainRevokedName(diags, d.Get(KeyName).(string), m.(Client))
				}
				return diags
			}
		}

		var params MikrotikItem // Parameters for MikroTik command

		if cmdBlock, ok = d.GetOk("sign"); ok {
			// {"number":"*54", ca: "Test-CA"}
			params = MikrotikItem{"number": d.Id()}
			crudMethod = crudSign
			// https://router/rest/certificate/sign
			command = "/sign"
		} else if cmdBlock, ok = d.GetOk("sign_via_scep"); ok {
			params = MikrotikItem{"template": d.Get("name").(string)}
			crudMethod = crudSignViaScep
			// https://router/rest/certificate/add-scep
			command = "/add-scep"
		} else if cmdBlock, ok = d.GetOk("import"); ok {
			return certImport(ctx, cmdBlock, d, m)
		} else {
			return diags
		}

		// []interface{map[string]interface{...}}
		for k, v := range cmdBlock.(*schema.Set).List()[0].(map[string]interface{}) {
			k = SnakeToKebab(k)
			switch v := v.(type) {
			case string:
				if v == "" {
					continue
				}
				params[k] = v
			case bool:
				params[k] = BoolToMikrotikJSON(v)
			default:
				panic("ResourceSystemCertificate resCreate: unhandled type switch")
			}
		}

		var resUrl = &URL{
			Path: resSchema[MetaResourcePath].Default.(string),
		}
		if m.(Client).GetTransport() == TransportREST {
			resUrl.Path += command
		}

		send := func() error { return m.(Client).SendRequest(crudMethod, resUrl, params, nil) }
		err := send()
		// RouterOS goes on signing after the request to sign is cut off (measured on 7.25.3), so then the provider
		// waits, too. It never got a request without a connection, and an error that it reports is final.
		if err != nil && (crudMethod != crudSign || !noAnswer(err) || dialError(err)) {
			return diag.FromErr(err)
		}

		// Not after add-scep: its answer only means that the router asks the server, where somebody may have to
		// approve the request. Without the server the certificate stays unsigned, and the apply works.
		if crudMethod == crudSign {
			if diags := waitForSignature(ctx, d, send, err, m.(Client)); diags.HasError() {
				return diags
			}
			return readWhenAnswered(ctx, resSchema, d, m.(Client))
		}

		return ResourceRead(ctx, resSchema, d, m)
	}

	resDelete := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		// {"number":"*54"}
		item := MikrotikItem{"numbers": d.Id()}

		var resUrl = &URL{
			Path: resSchema[MetaResourcePath].Default.(string),
		}
		var method crudMethod = crudRemove
		if _, ok := d.State().Attributes["ca"]; ok {
			// Not Root CA.
			method = crudRevoke
		}

		if m.(Client).GetTransport() == TransportREST {
			if _, ok := d.State().Attributes["ca"]; ok {
				// Not Root CA.
				resUrl.Path += "/issued-revoke"
			} else {
				// Root CA.
				resUrl.Path += "/remove"
			}
		}

		err := m.(Client).SendRequest(method, resUrl, item, nil)
		if err != nil {
			return diag.FromErr(err)
		}

		// Revoked, it is done with, also if it cannot be renamed: an error would keep it in the state.
		var diags diag.Diagnostics
		if method == crudRevoke {
			diags = renameRevoked(d.Id(), d.Get(KeyName).(string), m.(Client))
		}
		d.SetId("")
		return diags
	}

	return upgradeStringsToLists(&schema.Resource{
		CreateContext: resCreate,
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: resDelete,

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,

		Timeouts: &schema.ResourceTimeout{
			// The default of the SDK, which applied before, too: a large RSA key can take long on a slow router, and
			// only a certificate that is never signed waits for the end of it.
			Create: schema.DefaultTimeout(20 * time.Minute),
		},
	}, "subject_alt_name", "trust_store")
}

var (
	errNotSigned       = errors.New("not signed yet")
	errCertificateGone = errors.New("no longer on the router")
)

// finalError ends the wait for a signature.
type finalError struct{ error }

// notSigningError is errNotSigned after a command to sign that got no answer, with what the provider knows about it.
type notSigningError struct {
	sent    int   // how often the provider sent the command
	last    error // of the last command
	refusal error // of the change of the name: the router signs, or does not allow the change
}

func (e notSigningError) Error() string { return errNotSigned.Error() }
func (e notSigningError) Unwrap() error { return errNotSigned }

// signRefusedError is the answer to a command to sign that was sent again.
type signRefusedError struct{ error }

// signLostTime is how long the router may be gone while the provider waits for a signature.
var signLostTime = 3 * time.Minute

// noAnswer is true for a request that ended without the answer of the router: it may have carried it out.
func noAnswer(err error) bool { return transportError(err) || sessionEnded(err) }

// dialError is true if there was no connection to the router, so that it did not get the request.
func dialError(err error) bool {
	var opErr *net.OpError
	return errors.As(err, new(noConnectionError)) || errors.As(err, &opErr) && opErr.Op == "dial"
}

// busyError is true for a request that the router took and did not answer in time. While RouterOS signs, it answers no
// request over REST, ends each after 60 seconds, and still accepts connections at once (measured on 7.25.3).
func busyError(err error) bool {
	var netErr net.Error
	return !dialError(err) && (sessionEnded(err) || errors.As(err, &netErr) && netErr.Timeout())
}

// waitForSignature waits until the certificate has a fingerprint, which it gets with the signature. RouterOS mostly
// answers a sign when it is done, but not always (seen on 7.26rc4), and until then no setting takes the certificate:
// "input does not match any value". The certificate keeps its id in the state whatever happens. The wait ends with the
// create timeout, and before that only if the router is gone: one that is busy, see busyError, may still be signing.
//
// The first reads follow each other soon, as a signature mostly takes a second, and later ones after up to 10 seconds:
// a router that makes a large key is busy, and may cut off a request.
//
// signErr is the error of the command to sign, if it got no answer, or nil. Then the router may be signing, or not:
// it never got the command, it restarted, or it dropped the command. RouterOS signs one certificate at a time over REST,
// and drops a command that waits for its turn when its request ends (measured on 7.25.3). The provider sends it again
// once the router is not signing.
//
// Reading the certificate does not tell whether it is being signed, but giving it the name that it has does: RouterOS
// refuses every change while it signs, "Template being used!". Otherwise it takes this one, which changes nothing: the
// name was just read from the router, it is the only setting in the request, and RouterOS writes nothing to its log
// (measured on 7.25.3). Any refusal counts as signing. If the certificate was signed since the last read, RouterOS refuses
// to sign it again, whatever its CA, and does not change it (measured on 7.25.3).
func waitForSignature(ctx context.Context, d *schema.ResourceData, sign func() error, signErr error, c Client) diag.Diagnostics {
	timeout := d.Timeout(schema.TimeoutCreate)
	// check returns the name on the router, too, which another client may have changed.
	check := func() (name string, err error) {
		certs, err := ReadItems(&ItemId{Id, d.Id()}, "/certificate", c)
		switch {
		case err != nil:
			return "", err
		case len(*certs) == 0:
			return "", errCertificateGone
		case (*certs)[0]["fingerprint"] == "":
			return (*certs)[0][KeyName], errNotSigned
		}
		return "", nil
	}

	var lost time.Time // the start of the first request of those in a row that did not get to the router
	var idle time.Time // since when the router takes a change of the certificate, so it is not signing it
	unanswered, refused, sent := signErr != nil, false, 1
	err := retry.RetryContext(ctx, timeout, func() *retry.RetryError {
		start := time.Now()
		name, err := check()
		switch {
		case err == nil:
			return nil
		case errors.Is(err, errNotSigned):
			lost = time.Time{}
			if !unanswered {
				return retry.RetryableError(err)
			}
			if _, refusal := UpdateItem(&ItemId{Id, d.Id()}, "/certificate", MikrotikItem{KeyName: name}, c); refusal != nil {
				idle = time.Time{}
				return retry.RetryableError(notSigningError{sent, signErr, refusal})
			} else if idle.IsZero() {
				idle = time.Now()
			} else if time.Since(idle) >= settleTime && ctx.Err() == nil { // the first command can have been on its way
				idle = time.Time{}
				sent++
				if signErr = sign(); signErr == nil {
					unanswered = false
					return retry.RetryableError(err)
				}
				if !noAnswer(signErr) {
					// Once can be because the first command got there after all.
					if refused {
						return retry.NonRetryableError(finalError{signRefusedError{signErr}})
					}
					refused = true
				}
			}
			return retry.RetryableError(notSigningError{sent, signErr, nil})
		case busyError(err):
			lost = time.Time{}
			return retry.RetryableError(err)
		case noAnswer(err):
			if lost.IsZero() {
				lost = start
			}
			if time.Since(lost) <= signLostTime {
				return retry.RetryableError(err)
			}
		}
		return retry.NonRetryableError(finalError{err})
	})
	// The time is up, or Terraform was interrupted, maybe already during the request to sign. The certificate may have
	// been signed since the last read, and then it must not become tainted.
	var final finalError
	var notSigning notSigningError
	errors.As(err, &notSigning)
	if errors.As(err, &final) {
		err = final.error
	} else if err != nil {
		_, err = check()
	}

	cert := fmt.Sprintf("the certificate %q (id %s)", d.Get(KeyName), d.Id())
	res := diag.Diagnostic{
		Severity: diag.Error,
		Detail: "The certificate stays in the state, tainted. If the router has signed it in the meantime, " +
			"`terraform untaint` keeps it. If not, the next apply replaces it, which the router refuses while it still signs.",
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errCertificateGone):
		res.Summary, res.Detail = cert+" was removed from the router before it was signed", ""
	case errors.As(err, new(signRefusedError)):
		res.Summary = fmt.Sprintf("the router does not sign %s: %v", cert, err)
		res.Detail = "The certificate stays in the state, tainted, and the next apply replaces it."
	case busyError(err) || errors.Is(err, errNotSigned):
		if errors.Is(ctx.Err(), context.Canceled) {
			res.Summary = cert + " is on the router, but it was not signed yet when Terraform was interrupted"
			break
		}
		res.Summary = fmt.Sprintf("%s is on the router, but RouterOS has not signed it within the create timeout of %s", cert, timeout)
		if errors.Is(err, errNotSigned) && notSigning.sent > 0 && notSigning.refusal == nil {
			res.Detail += fmt.Sprintf(" The router was not signing it. The provider sent the command to sign %d time(s), and "+
				"the last one failed: %v", notSigning.sent, notSigning.last)
			break
		}
		res.Detail += " A large RSA key takes long on a slow router: raise `create` in the `timeouts` block of the " +
			"resource, or use an elliptic curve."
		if notSigning.refusal != nil {
			res.Detail += fmt.Sprintf(" The provider takes the router to be signing, because it refuses to change the "+
				"certificate: %v", notSigning.refusal)
		}
	case noAnswer(err):
		res.Summary = fmt.Sprintf("the router stopped answering after the command to sign %s, so it is not known whether "+
			"it is signed: %v", cert, err)
	default:
		res.Summary = fmt.Sprintf("%s is on the router, and it may not be signed: reading it failed: %v", cert, err)
	}
	return diag.Diagnostics{res}
}

// readWhenAnswered is ResourceRead for a certificate that was just signed. The router may sign another one by now, and be
// busy, see busyError: an error would make a certificate tainted that is fine. The first read comes in any case, also if
// the time is up.
func readWhenAnswered(ctx context.Context, s map[string]*schema.Schema, d *schema.ResourceData, c Client) diag.Diagnostics {
	id := &ItemId{Id, d.Id()}
	certs, err := ReadItems(id, "/certificate", c)
	if err != nil && busyError(err) {
		found := make(chan *[]MikrotikItem, 1) // a read can outlive the wait
		err = retry.RetryContext(ctx, d.Timeout(schema.TimeoutCreate), func() *retry.RetryError {
			certs, err := ReadItems(id, "/certificate", c)
			switch {
			case err == nil:
				found <- certs
				return nil
			case busyError(err):
				return retry.RetryableError(err)
			}
			return retry.NonRetryableError(err)
		})
		if err == nil {
			certs = <-found
		}
	}
	if err != nil {
		return diag.FromErr(err)
	}
	if len(*certs) == 0 { // removed meanwhile
		d.SetId("")
		return nil
	}
	return MikrotikResourceDataToTerraform((*certs)[0], s, d)
}

// certImportMu lets one import run at a time.
var certImportMu sync.Mutex

type routerCertificate struct {
	name, fingerprint, serial, ca string
	revoked                       bool
}

// certificates returns the certificates on the router by their id. A template has no fingerprint.
func certificates(c Client) (map[string]routerCertificate, error) {
	items, err := PrintItems("/certificate", nil, MikrotikItem{".proplist": ".id,name,fingerprint,serial-number,ca,revoked"}, c)
	if err != nil {
		return nil, err
	}
	certs := make(map[string]routerCertificate, len(items))
	for _, item := range items {
		certs[item.GetID(Id)] = routerCertificate{item[KeyName], item["fingerprint"], item["serial-number"], item["ca"], isRevoked(item)}
	}
	return certs, nil
}

// isRevoked returns whether a certificate as the router shows it is revoked: it has "true", or with a .proplist the time of
// the revocation (measured on 7.25.3), and nothing if it is not.
func isRevoked(cert MikrotikItem) bool {
	return !slices.Contains([]string{"", "false", "no"}, cert["revoked"])
}

// explainRevokedName says in the first error why a certificate was not created, if a revoked one has its name.
func explainRevokedName(diags diag.Diagnostics, name string, c Client) {
	certs, err := certificates(c)
	if err != nil {
		return // the router said what is wrong
	}
	for id, cert := range certs {
		if cert.name == name && cert.revoked {
			diags[0].Detail = revokedName(name, id, cert.serial)
		}
	}
}

// revokedName says what to do about a revoked certificate that has the name. The CRL is made from the revoked
// certificates on the router, so the next one does not list a certificate that was removed. For a CA with a CRL host,
// RouterOS refuses to remove it (measured on 7.25.3).
func revokedName(name, id, serial string) string {
	return fmt.Sprintf("the router has a revoked certificate with the name %q (id %s). Rename it on the router, for example to "+
		"%q, or choose another name for the new one. Do not remove it: the CRL of its CA would no longer list it", name, id,
		revokedCertificateName(name, serial))
}

// renameRevoked makes the name of a certificate free that the provider has just revoked. RouterOS keeps the certificate
// under its name, and the CRL lists it by its serial number, so it stays there. Settings of the router that use the
// certificate go on with it, whatever its name, so there is always a warning, and never an error.
func renameRevoked(id, name string, c Client) diag.Diagnostics {
	const inUse = "Services that use it go on using it. If you replaced it under the same name, run `terraform apply` again " +
		"to give them the new one."
	warn := func(summary, detail string) diag.Diagnostics {
		return diag.Diagnostics{{Severity: diag.Warning, Summary: summary, Detail: detail}}
	}
	keepsName := func(why, detail string) diag.Diagnostics {
		return warn(fmt.Sprintf("Certificate %q (id %s) is revoked, but could not be renamed: %s", name, id, why),
			"A new certificate with this name fails until you rename the revoked one on the router. Do not remove it: the CRL of "+
				"its CA would no longer list it. "+detail)
	}

	certs, err := ReadItems(&ItemId{Id, id}, "/certificate", c)
	switch {
	case err != nil:
		return keepsName(err.Error(), inUse)
	case len(*certs) == 0: // removed with its CA
		return nil
	}
	cert := (*certs)[0]
	if !isRevoked(cert) {
		return warn(fmt.Sprintf("Certificate %q (id %s) is not shown as revoked, although RouterOS reported no error", name, id),
			"It keeps its name: revoke it on the router.")
	}
	detail := inUse + issuedByRevoked(cert[KeyName], c)
	revoked := revokedCertificateName(cert[KeyName], cert["serial-number"])
	switch {
	case cert["serial-number"] == "":
		return keepsName("it has no serial number", detail)
	case strings.HasSuffix(cert[KeyName], revokedCertificateName("", cert["serial-number"])):
		revoked = cert[KeyName] // by a destroy that was killed before the state was saved
	default:
		rename := func() error {
			_, err := UpdateItem(&ItemId{Id, id}, "/certificate", MikrotikItem{KeyName: revoked}, c)
			return err
		}
		if err = rename(); err != nil && noAnswer(err) {
			err = rename() // the router may have done it, and once more does no harm
		}
		if err != nil {
			return keepsName(err.Error(), detail)
		}
	}
	return warn(fmt.Sprintf("Certificate %q (id %s) is revoked, and now named %q on the router", name, id, revoked), detail)
}

// issuedByRevoked is a sentence on the certificates that a revoked CA has issued, or "" if there are none. After its
// replacement under the same name nothing in the plan shows that they have the revoked CA. They are read before the
// rename, which their "ca" follows.
func issuedByRevoked(ca string, c Client) string {
	certs, err := certificates(c)
	if err != nil {
		return ""
	}
	var names []string
	for _, cert := range certs {
		if cert.ca == ca && !cert.revoked {
			names = append(names, fmt.Sprintf("%q", cert.name))
		}
	}
	if len(names) == 0 {
		return ""
	}
	slices.Sort(names)
	if n := len(names); n > 3 {
		names = append(names[:3], fmt.Sprintf("%d more", n-3))
	}
	return fmt.Sprintf(" It issued %s: after a replacement they keep the revoked CA until you replace them, too (see the "+
		"guide \"Certificate rotation\").", strings.Join(names, ", "))
}

// revokedCertificateName is the name for a revoked certificate that makes its old one free.
func revokedCertificateName(name, serial string) string {
	return strings.TrimSuffix(name+"-revoked-"+serial, "-")
}

// readPEM returns the fingerprints of the certificates in the text, as RouterOS shows them, and whether it has a
// private key. RouterOS imports what encoding/pem finds: neither takes an indented text. A key counts also if it is
// damaged or indented, so that one that RouterOS skips is noticed.
func readPEM(text string) (fingerprints []string, hasKey bool) {
	for block, rest := pem.Decode([]byte(text)); block != nil; block, rest = pem.Decode(rest) {
		if block.Type == "CERTIFICATE" {
			if f := fmt.Sprintf("%x", sha256.Sum256(block.Bytes)); !slices.Contains(fingerprints, f) {
				fingerprints = append(fingerprints, f)
			}
		}
	}
	return fingerprints, strings.Contains(text, "PRIVATE KEY-----")
}

// Headers of a certificate in PEM. RouterOS skips the older ones, TRUSTED and X509, without an error (measured on 7.25.3).
var (
	reCertificateBegin = regexp.MustCompile(`BEGIN (TRUSTED |X509 )?CERTIFICATE-`)
	reCertificateEnd   = regexp.MustCompile(`END (TRUSTED |X509 )?CERTIFICATE-`)
)

// skippedCertificates returns an error if the text has a certificate that readPEM does not find, because it is indented
// or damaged, or has another header. RouterOS skips most of those without an error, and imports the others: of a chain
// only the issuer, with the name of the certificate. One of the two lines around a certificate may be damaged, so the
// larger number of them counts. The error has nothing of the text, which may hold the private key.
func skippedCertificates(text string) error {
	marked := max(len(reCertificateBegin.FindAllString(text, -1)), len(reCertificateEnd.FindAllString(text, -1)))
	found := 0
	for block, rest := pem.Decode([]byte(text)); block != nil; block, rest = pem.Decode(rest) {
		if block.Type == "CERTIFICATE" {
			found++
		}
	}
	if found < marked {
		return fmt.Errorf("has a certificate that cannot be read (certificates in the text: %d, certificates that can be "+
			"read: %d). RouterOS may skip it without an error. Its PEM text is indented or damaged, or starts with BEGIN TRUSTED "+
			"CERTIFICATE or BEGIN X509 CERTIFICATE instead of BEGIN CERTIFICATE: correct it, or remove it. In a heredoc, <<-EOT "+
			"removes the indentation", marked, found)
	}
	return nil
}

// ownCertificates returns the fingerprints of the certificates in the text that it can be meant for: of a chain in any
// order the one at its end, and not the issuers. A CA is one only if the text has nothing but CAs.
func ownCertificates(text string) ([]string, error) {
	fingerprints, _ := readPEM(text)
	if len(fingerprints) < 2 {
		return fingerprints, nil
	}
	var certs []*x509.Certificate
	for block, rest := pem.Decode([]byte(text)); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		certs = append(certs, cert)
	}
	var own, authorities []string
	for _, cert := range certs {
		if slices.ContainsFunc(certs, func(c *x509.Certificate) bool { return isIssuer(cert, c) }) {
			continue
		}
		f := fmt.Sprintf("%x", sha256.Sum256(cert.Raw))
		if cert.IsCA {
			authorities = append(authorities, f)
		} else {
			own = append(own, f)
		}
	}
	if len(own) == 0 {
		own = authorities
	}
	if len(own) == 0 {
		return nil, errors.New("they are the issuers of each other")
	}
	return own, nil
}

// isIssuer returns whether issuer is the one of cert, by the names and, if both have them, the key identifiers. A
// self-signed certificate has no other issuer: the next one of a CA often has the same name.
func isIssuer(issuer, cert *x509.Certificate) bool {
	return bytes.Equal(cert.RawIssuer, issuer.RawSubject) && !bytes.Equal(cert.RawIssuer, cert.RawSubject) &&
		(len(cert.AuthorityKeyId) == 0 || len(issuer.SubjectKeyId) == 0 || bytes.Equal(cert.AuthorityKeyId, issuer.SubjectKeyId))
}

// keyFileHasOnlyKey returns an error if the import of the key would bring certificates, too: ones that are neither the
// certificate of the resource nor on the router. RouterOS would give them the name, and they would stay there, trusted,
// outside the state.
func keyFileHasOnlyKey(keyPEM, fingerprint string, before map[string]routerCertificate) error {
	inFile, _ := readPEM(keyPEM)
	for _, f := range notOnRouter(inFile, before) {
		if f != fingerprint {
			return errors.New("key_file_content also has a certificate, which RouterOS would import with the name of this one: " +
				"leave only the key in it, and import the certificate with its own resource")
		}
	}
	return nil
}

// notOnRouter returns the fingerprints that no certificate in before has.
func notOnRouter(fingerprints []string, before map[string]routerCertificate) []string {
	return slices.DeleteFunc(slices.Clone(fingerprints), func(f string) bool {
		for _, cert := range before {
			if cert.fingerprint == f {
				return true
			}
		}
		return false
	})
}

// newCertificates returns the ids of the certificates with the name, and the fingerprint unless it is "", that are not
// in before. After an import that failed it looks for a few seconds, as RouterOS may still be at it. A request that
// fails on the way to the router is tried again, also when Terraform is interrupted: without its id the state loses the
// certificate.
func newCertificates(ctx context.Context, name, fingerprint string, before map[string]routerCertificate, failed bool, c Client) ([]string, error) {
	var found []string
	err := retryUntilSettled(ctx, failed, func() (bool, *retry.RetryError) {
		after, err := certificates(c)
		if err != nil {
			if transportError(err) {
				return false, retry.RetryableError(err)
			}
			return false, retry.NonRetryableError(err)
		}
		found = nil
		for id, cert := range after {
			if _, old := before[id]; !old && id != "" && cert.name == name && (fingerprint == "" || cert.fingerprint == fingerprint) {
				found = append(found, id)
			}
		}
		return len(found) > 0, nil
	})
	if err != nil {
		return nil, fmt.Errorf("looking for the certificate %q after its import failed, so it may be on the router "+
			"outside the state: %w", name, err)
	}
	slices.Sort(found)
	return found, nil
}

// certHasKey returns an error if the certificate has no private key after the import of one: RouterOS may take the
// file without an error and import nothing from it. A key on a smart card counts, too.
func certHasKey(id, name string, c Client) error {
	res, err := ReadItems(&ItemId{Id, id}, "/certificate", c)
	if err != nil {
		return err
	}
	for _, cert := range *res {
		if BoolFromMikrotikJSON(cert["private-key"]) || BoolFromMikrotikJSON(cert["smart-card-key"]) {
			return nil
		}
	}
	return fmt.Errorf("RouterOS reported no error for the key, but the certificate %q has no private key: check that the "+
		"key belongs to the certificate, the passphrase, and that the PEM text of the key is not damaged or indented", name)
}

// certImportSettings returns the settings of an imported certificate that the configuration has. The import
// leaves them at the defaults of RouterOS, which let every service trust the certificate. They are the
// attributes an update can change; the others, such as common_name, come with the file.
func certImportSettings(s map[string]*schema.Schema, d *schema.ResourceData) MikrotikItem {
	settings := make(map[string]*schema.Schema)
	for name, attr := range s {
		if reMetadataFields.MatchString(name) || attr.Optional && !attr.ForceNew {
			settings[name] = attr
		}
	}
	item, _ := TerraformResourceDataToMikrotik(settings, d)
	return item
}

// temporaryFileLeft tells the user about a file with the content of an attribute that is still on the router. It
// names the file only. After an import that worked it is a warning: with an error Terraform would replace the
// certificate.
func temporaryFileLeft(name, attribute string, err error, failed bool) diag.Diagnostic {
	severity := diag.Warning
	if failed {
		severity = diag.Error
	}
	return diag.Diagnostic{
		Severity: severity,
		Summary:  fmt.Sprintf("The file %q with %s may still be on the router: delete it there", name, attribute),
		Detail: fmt.Sprintf("The provider wrote %s to this temporary file for the import, and could not remove it: %v. "+
			"It may hold the private key.", attribute, err),
	}
}
