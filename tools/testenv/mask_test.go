package main

import (
	"strings"
	"testing"
	"time"
)

// Every form a credential was seen in or may come in. The secret is SECRET,
// in parts for a value over several lines; want is the whole output.
func TestMask(t *testing.T) {
	pem := "-----BEGIN RSA PRIVATE KEY-----\nU0VDUkVU\nU0VDUkVUMg==\n-----END RSA PRIVATE KEY-----"
	for name, tc := range map[string]struct{ in, want string }{
		"JSON":                {`{"private-key":"SECRET","name":"wg1","password":"SEC\"RET"}`, `{"private-key":"***","name":"wg1","password":"***"}`},
		"JSON, spaces":        {`  "private_key": "SECRET",`, `  "private_key": "***",`},
		"JSON in a string":    {`"{\"password\":\"SEC\\\"RET\",\"name\":\"a\"}"`, `"{\"password\":\"***\",\"name\":\"a\"}"`},
		"JSON, a number":      {`{"password":12345678,"name":"a"}`, `{"password":***,"name":"a"}`},
		"JSON, empty":         {`{"password":"","name":"a","secret":null}`, `{"password":"","name":"a","secret":null}`},
		"HCL":                 {`    ipsec_secret    = "SECRET" # why`, `    ipsec_secret    = "***" # why`},
		"HCL, a plan":         {`  ~ password = "SECRET" -> "SECRET2" # forces`, `  ~ password = "***" -> "***" # forces`},
		"HCL, sensitive":      {`  ~ password = (sensitive value)`, `  ~ password = (sensitive value)`},
		"HCL, heredoc":        {"a = 1\nprivate_key = <<EOT\nSECRET\nSECRET\nEOT\nb = 2", "a = 1\nprivate_key = ***\n***\n***\nEOT\nb = 2"},
		"state":               {`  passphrase = my SECRET words`, `  passphrase = ***`},
		"API word":            {`=name=a =password=SEC RET =comment=b`, `=name=a =password=*** =comment=b`},
		"API word, quoted":    {`["/ppp/secret/add" "=password=SEC RET" "=name=a"]`, `["/ppp/secret/add" "=password=***" "=name=a"]`},
		"API word, last":      {`=preshared-key=SECRET=`, `=preshared-key=***`},
		"command":             {`set wpa2-pre-shared-key=SECRET name=a`, `set wpa2-pre-shared-key=*** name=a`},
		"Go map":              {`map[name:a private-key:SECRET]`, `map[name:a private-key:***`},
		"import diff":         {"- \t\"preshared_key\": \"SECRET\",\n+ \t\"preshared_key\": \"SECRET2\",", "- \t\"preshared_key\": \"***\",\n+ \t\"preshared_key\": \"***\","},
		"import diff, joined": {"  \t\"private_key\": strings.Join({\n- \t\t\"SECRET\",\n+ \t\t\"SECRET2\",\n  \t}, \"\"),\n  \t\"name\": \"a\",", "  \t\"private_key\": ***\n***\n***\n  \t}, \"\"),\n  \t\"name\": \"a\","},
		"check":               {`Check 2/5 error: x: Attribute 'keys.0.private_key' expected "SECRET", got "SECRET2"`, `Check 2/5 error: x: Attribute 'keys.0.private_key' expected "***", got "***"`},
		"PEM":                 {"a\n" + pem + "\nb", "a\n***\n***\n***\n***\nb"},
		"PEM, one line":       {`"key":"` + strings.ReplaceAll(pem, "\n", `\n`) + `","name":"a"`, `"key":"***","name":"a"`},
		"PEM, in a diff":      {"- \t\t\"-----BEGIN PRIVATE KEY-----\\n\",\n- \t\t\"U0VDUkVU\\n\",\n+ \tname: a", "- \t\t\"***\n***\n+ \tname: a"},
		"PEM, no end":         {"-----BEGIN PRIVATE KEY-----\nU0VDUkVU\n    x_test.go:3: next", "***\n***\n    x_test.go:3: next"},
		"public PEM":          {"-----BEGIN CERTIFICATE-----\nQUJD", "-----BEGIN CERTIFICATE-----\nQUJD"},
		"Basic":               {`Authorization: Basic SECRET`, `Authorization: ***`},
		"Digest":              {`Authorization: Digest username="a", response="SECRET"`, `Authorization: ***`},
		"own scheme":          {`"Authorization":"token SECRET","a":"b"`, `"Authorization":"***","a":"b"`},
		"header map":          {`map[Authorization:[Bearer SECRET] Accept:[*/*]]`, `map[Authorization:[***] Accept:[*/*]]`},
		"scheme alone":        {`sent Bearer SECRET-2 to it`, `sent Bearer *** to it`},
		"URL":                 {`dial http://user:SEC@RET@127.0.0.1:3128/x`, `dial http://user:***@127.0.0.1:3128/x`},
		"variables":           {`of ENVSECRETLONGER and ENVSECRET, AWSSECRET, pw, line one`, `of *** and ***, ***, ***, ***`},

		"planned value":           {`planned value .password: was cty.StringVal("SECRET"), but now cty.StringVal("SECRET2")`, `planned value .password: was cty.StringVal***`},
		"validation":              {`Error: expected length of passphrase to be in the range (8 - 63), got SEC RET`, `Error: expected length of passphrase to be in the range (8 - 63), got ***`},
		"nested block":            {"  \"secret\": {\n    \"a\": {\n      \"b\": \"SECRET\"\n    },\n    \"c\": \"SECRET\"\n  },\n  \"name\": \"a\"", "  \"secret\": ***\n***\n***\n***\n***\n  },\n  \"name\": \"a\""},
		"block, no end":           {"    x_test.go:1: password = [\n        \"SECRET\",\n    x_test.go:2: next", "    x_test.go:1: password = ***\n***\n    x_test.go:2: next"},
		"block, flat":             {"password = [\n\"SECRET\",\n]\nb = 1", "password = ***\n***\n]\nb = 1"},
		"no-break space":          {"-\u00a0\"private_key\":\u00a0(\n-\u00a0\u00a0\"\"\"\n-\u00a0\u00a0SECRET\n-\u00a0),", "- \"private_key\": ***\n***\n***\n- ),"},
		"syntax error":            {"invalid token: unexpected {\n  x\nthe reason", "invalid token: ***\n***\nthe reason"},
		"sentence, single quotes": {"Password: 'SEC RET'", "Password: '***'"},
		"sentence, backticks":     {"Password: `SEC RET`", "Password: `***`"},
		"sentence, no end":        {`password: "SEC RET goes on`, `password: "***`},
		"sentence, list":          {`password: [SECRET RET2]`, `password: ***`},
		"sentence, struct":        {"Password: Secret {\n  x: \"RET2\",\n}\nb", "Password: ***\n***\n}\nb"},
		"sentence, another key":   {`password: must differ, secret=SECRET "x"`, `password: must differ, secret=*** ***`},
		"block, not indented":     {"password = [\nSECRET\n]\nb = 1", "password = ***\n***\n]\nb = 1"},
		"block, blank line":       {"password = [\n\n  SECRET\n]\nb = 1", "password = ***\n***\n***\n]\nb = 1"},
		"sentence, late quote":    {`password: is not 'SEC RET', secret: x y`, `password: is not ***`},
		"name of a resource":      {`routeros_ppp_secret.test: Attribute 'name' expected "user1", got "user2"`, `routeros_ppp_secret.test: Attribute 'name' expected "user1", got "user2"`},

		"tab":                        {"set password=SEC\tRET name=a", "set password=*** name=a"},
		"tab, another key":           {"password=SEC\tsecret: RET2", "password=***\tsecret: ***"},
		"tab, another key, spaced":   {"password=SEC\tRET\twpa2-psk = RET2", "password=***\twpa2-psk = ***"},
		"tab, another key, quoted":   {"password=SEC\t\"secret\": \"RET2\"", "password=***\t\"secret\": \"***\""},
		"arrow, another key":         {"password=SEC\tname=x -> secret = RET2 b", "password=*** -> *** = *** b"},
		"API word after a key":       {"=password=token =password=SEC RET, b", "=password=*** =password=***"},
		"reason after no secret":     {"password = (sensitive value): Error: password: must be at least 8 long", "password = (sensitive value): Error: password: must be at least 8 long"},
		"reason after an empty one":  {`password = "": password: must be at least 8 long`, `password = "": password: must be at least 8 long`},
		"no reason after a secret":   {"secrets:SEC;name=x secret: RET2 b", "secrets:*** secret: ***"},
		"a key as the value":         {"password=secret: RET2", "password=*** ***"},
		"a key in the value":         {"password=SEC;token= RET2 b", "password=*** *** b"},
		"tab, a word like a key":     {"set password=SEC\tsecret name=a", "set password=*** name=a"},
		"heredoc, word in the text":  {"password = <<E\nEASECRET\nE \nb = 2", "password = ***\n***\nE \nb = 2"},
		"heredoc, word with a dash":  {"password = <<-END-KEY\n  END\n  SECRET\n  END-KEY\nb = 2", "password = ***\n***\n***\n  END-KEY\nb = 2"},
		"heredoc, removed":           {"- password = <<-EOT\n    SECRET\n  EOT -> null\nError: b", "- password = ***\n***\n  EOT -> null\nError: b"},
		"heredoc, unknown":           {"~ password = <<-EOT\n    SECRET\n  EOT -> (known after apply) # forces replacement\nError: b", "~ password = ***\n***\n  EOT -> (known after apply) # forces replacement\nError: b"},
		"heredoc, arrow in the text": {"password = <<EOT\nEOT -> SECRET\nEOT\nb = 2", "password = ***\n***\nEOT\nb = 2"},
		"heredoc, no end":            {"password = <<E\nSECRET\n    x_test.go:2: next", "password = ***\n***\n    x_test.go:2: next"},
		"block, flat, no quotes":     {"password = [\nSECRET\nRET2\n]\nb = 1", "password = ***\n***\n***\n]\nb = 1"},
		"block, flat, blank first":   {"password = [\n\nSECRET\nRET2\n]\nb = 1", "password = ***\n***\n***\n***\n]\nb = 1"},
		"block, flat, no end":        {"password = [\nSECRET\n--- FAIL: TestAccA (1.00s)\nb = 1", "password = ***\n***\n--- FAIL: TestAccA (1.00s)\nb = 1"},
		"secrets":                    {`secrets = ["SECRET", "RET2"]`, `secrets = ***`},
		"secrets, API":               {`=secrets=SECRET,RET2 =id=1`, `=secrets=*** =id=1`},
		"secrets, state":             {"  secrets.0 = SECRET\n  secrets.# = 1", "  secrets.0 = ***\n  secrets.# = 1"},
		"secrets, check":             {`x: Attribute 'secrets.0' expected "SECRET", got "RET2"`, `x: Attribute 'secrets.0' expected "***", got "***"`},

		"no secret": {`Error: from RouterOS device: password: must be at least 8 long`, `Error: from RouterOS device: password: must be at least 8 long`},
		"no value":  {`password-authentication=yes public_key = "abc" with routeros_ppp_secret.test, always_allow_password_login: true`, `password-authentication=yes public_key = "abc" with routeros_ppp_secret.test, always_allow_password_login: true`},
		"test":      {`    resource_ppp_secret_test.go:29: Step 1/2 error: x`, `    resource_ppp_secret_test.go:29: Step 1/2 error: x`},
	} {
		m := newMasker([]string{"X_TOKEN=ENVSECRET", "Y_TOKEN=ENVSECRETLONGER", "AWS_SECRET_ACCESS_KEY=AWSSECRET",
			"ROS_PASSWORD=pw", "SHORT_TOKEN=1", "CA_PRIVATE_KEY=line one\nline two", "HOME=/home"})
		if got := m.text(tc.in); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tc.want)
		}
	}
}

// A line may have megabytes. It takes as long as the same text in short
// lines, not much longer because every key looks at the whole rest of it.
func TestMaskLongLine(t *testing.T) {
	m := newMasker(nil)
	for _, part := range []string{"token: a b ", "=token=a =b=c "} {
		took := func(repeat, lines int) time.Duration {
			text := strings.Repeat(strings.Repeat(part, repeat)+"\n", lines)
			start := time.Now()
			m.text(text)
			return time.Since(start)
		}
		const n = 1 << 15
		if long, short := took(n, 1), took(n/64, 64); long > 5*short {
			t.Errorf("a line of %q took %s, in 64 lines %s", part, long, short)
		}
	}
}
