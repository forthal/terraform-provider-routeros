package routeros

import (
	"regexp"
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
	secretFields = map[string]string{
		"/container":      "env",
		"/container/envs": "value",
		"/user/ssh-keys":  "key",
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
	for menu, name := range secretFields {
		if field != name {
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

// maskWords returns the words of an API request for the log: the command, =field=value and ?field=value.
func maskWords(path string, words []string) string {
	masked := make([]string, len(words))
	for i, word := range words {
		masked[i] = word
		name := strings.TrimLeft(word, "=?")
		if field, value, ok := strings.Cut(name, "="); ok && len(name) < len(word) {
			masked[i] = word[:len(word)-len(value)] + maskValue(path, field, value)
		}
	}
	return strings.Join(masked, " ")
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

// maskJSON returns the body of a REST request or reply for the log.
func maskJSON(path string, body []byte) string {
	return reJSONString.ReplaceAllStringFunc(string(body), func(s string) string {
		m := reJSONString.FindStringSubmatch(s)
		return `"` + m[1] + `"` + m[2] + `"` + maskValue(path, m[1], m[3]) + `"`
	})
}
