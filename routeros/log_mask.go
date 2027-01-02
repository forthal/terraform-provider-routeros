package routeros

import (
	"cmp"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-routeros/routeros/v3"
	"github.com/go-routeros/routeros/v3/proto"
)

// maskedValue stands for a secret in the debug log.
const maskedValue = "(sensitive)"

var (
	// reSecretField matches the RouterOS fields whose value stays out of the log in every menu, by the end
	// of the name (security.passphrase, wpa2-pre-shared-key). contents is a file, which may be a private
	// key (routeros_system_certificate), and client-config of a WireGuard peer has one.
	reSecretField = regexp.MustCompile(`(^|[.-])(password|passphrase|secrets?|psk|pin|pre-?shared-key|private-key|` +
		`auth-key|md5-key|reconfigure-key|protection-key|static-key-[0-3]|trap-community|supplicant-identity|` +
		`contents|client-config|client-qr)$`)

	// secretFields are the ones of a single menu: other menus have harmless fields of the same name.
	// Some menus have no resource (routeros_api_command prints them).
	secretFields = map[string][]string{
		"/app": { // cmds and what follows have the passwords of the containers from yaml and environment.
			"environment", "yaml", "cmds", "configs", "container-command-lines", "default-credentials", "variables-to-use-in-environment",
		},
		"/cmr/alert":                        {"action.http-headers"},
		"/container":                        {"env", "env-current"},
		"/container/envs":                   {"value"},
		"/disk":                             {"encryption-key"},
		"/interface/l2tp-ether":             {"send-cookie", "peer-cookie"},
		"/interface/macsec":                 {"cak"},
		"/iot/bluetooth/peripheral-devices": {"mtik-key"},
		"/iot/lora/servers":                 {"key"},
		"/ip/ipsec/installed-sa":            {"enc-key"},
		"/ip/ipsec/key/psk":                 {"key"},
		"/routing/rip/keys":                 {"key"},
		"/snmp/community":                   {"name"}, // the secret of SNMP v1 and v2c
		"/system/ntp/key":                   {"key-val"},
		"/system/script/environment":        {"value"},
		"/user-manager/advanced":            {"paypal-signature"},
		"/user-manager/user":                {"attributes"}, // and of its groups
		"/user/ssh-keys":                    {"key"},
		"/zerotier":                         {"identity"}, // with the private key; identity.public has none
	}

	// reJSONString matches a field of a JSON object with a string value. RouterOS sometimes sends a backslash
	// JSON does not allow, so the body is not parsed.
	reJSONString = regexp.MustCompile(`(?s)"((?:[^"\\]|\\.)*)"(\s*:\s*)"((?:[^"\\]|\\.)*)"`)
)

// secretField tells whether the log hides the field. path is the one of the request, so it may end with a
// command or an ID.
func secretField(path, field string) bool {
	field = strings.TrimPrefix(field, "!")
	if reSecretField.MatchString(field) {
		return true
	}
	for menu, names := range secretFields {
		if !slices.Contains(names, field) {
			continue
		}
		if rest, ok := strings.CutPrefix(path, menu); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
			return true
		}
	}
	return false
}

// maskValue returns the value as the log shows it. An empty one is no secret.
func maskValue(path, field, value string) string {
	if value != "" && secretField(path, field) {
		return maskedValue
	}
	return value
}

// maskWords returns the words of a request for the log: a command, =field=value, and the ones of a query,
// field=value, ?field=value and ?>field=value.
func maskWords(path string, words []string) []string {
	masked := make([]string, len(words))
	for i, word := range words {
		masked[i] = word
		if field, value, ok := strings.Cut(strings.TrimLeft(word, "=?"), "="); ok {
			masked[i] = word[:len(word)-len(value)] + maskValue(path, strings.TrimLeft(field, "<>-"), value)
		}
	}
	return masked
}

// maskURL returns the URL of a REST request for the log and for errors, with the secrets in the query hidden.
// path is the menu.
func maskURL(path, requestURL string) string {
	base, query, ok := strings.Cut(requestURL, "?")
	if !ok {
		return requestURL
	}
	words := strings.Split(query, "&")
	for i, word := range words {
		key, value, _ := strings.Cut(word, "=")
		field, err := url.QueryUnescape(key)
		if value != "" && (err != nil || secretField(path, strings.TrimLeft(field, "?<>-"))) {
			words[i] = key + "=" + maskedValue
		}
	}
	return base + "?" + strings.Join(words, "&")
}

// maskItem returns the fields of a request for the log.
func maskItem(path string, item MikrotikItem) MikrotikItem {
	masked := make(MikrotikItem, len(item))
	for field, value := range item {
		masked[field] = maskValue(path, field, value)
	}
	var words []string
	if q, ok := item[restQueryKey]; ok && json.Unmarshal([]byte(q), &words) == nil {
		if b, err := json.Marshal(maskWords(path, words)); err == nil {
			masked[restQueryKey] = string(b)
		}
	}
	return masked
}

// maskReply returns the reply of the API for the log.
func maskReply(path string, reply *routeros.Reply) string {
	mask := func(sen *proto.Sentence) *proto.Sentence {
		if sen == nil {
			return nil
		}
		masked := &proto.Sentence{Word: sen.Word, Tag: sen.Tag}
		for _, p := range sen.List {
			masked.List = append(masked.List, proto.Pair{Key: p.Key, Value: maskValue(path, p.Key, p.Value)})
		}
		return masked
	}
	masked := &routeros.Reply{Done: mask(reply.Done)}
	for _, sen := range reply.Re {
		masked.Re = append(masked.Re, mask(sen))
	}
	return masked.String()
}

// maskJSON returns the body of a REST reply for the log.
func maskJSON(path string, body []byte) string {
	return reJSONString.ReplaceAllStringFunc(string(body), func(s string) string {
		m := reJSONString.FindStringSubmatch(s)
		return `"` + m[1] + `"` + m[2] + `"` + maskValue(path, m[1], m[3]) + `"`
	})
}

// hideSecrets takes secrets out of a text of somebody else, such as an error of RouterOS that repeats the value it refuses,
// also where it has quotes and backslashes as in Go or JSON. One of up to three characters stays: it is part of too many words.
func hideSecrets(text string, secrets ...string) string {
	forms := []string{}
	for _, secret := range secrets {
		if len(secret) < 4 {
			continue
		}
		quoted := strconv.Quote(secret)
		inJSON, _ := json.Marshal(secret)
		forms = append(forms, secret, quoted[1:len(quoted)-1], string(inJSON[1:len(inJSON)-1]))
	}
	// The longest one first: the end of a secret would stay where it begins with another one.
	slices.SortFunc(forms, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	pairs := []string{}
	for _, form := range forms {
		pairs = append(pairs, form, maskedValue)
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// secretsIn returns the secrets of a request.
func secretsIn(path string, item MikrotikItem) (secrets []string) {
	for field, value := range item {
		if maskValue(path, field, value) != value {
			secrets = append(secrets, value)
		}
	}
	return secrets
}

// maskedError is an error whose text has no secrets.
type maskedError struct {
	error
	text string
}

func (e maskedError) Error() string { return e.text }
func (e maskedError) Unwrap() error { return e.error }

// maskError hides the secrets of a request in its error.
func maskError(path string, item MikrotikItem, err error) error {
	if text := hideSecrets(err.Error(), secretsIn(path, item)...); text != err.Error() {
		return maskedError{err, text}
	}
	return err
}
