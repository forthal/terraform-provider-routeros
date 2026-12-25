package main

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"sync"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The secrets of an item that was on the router before the probe, such as the key of a
// VPN, the probe never writes, not even the value it has read: a login may see only a
// mask of it, and RouterOS can keep another form than it was given. It measures them on
// items of its own. An item with a secret it leaves alone as a whole where it can add
// one, as a write to another argument can change the secret, too.

const whySecret = "it is a secret, and the probe writes one only to an item of its own"

var errSecret = errors.New(whySecret)

// providerSecrets are the arguments that the provider has, and whether each is Sensitive.
var providerSecrets = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, r := range routeros.Provider().ResourcesMap {
		menu, ok := r.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path, _ := menu.Default.(string)
		for name, s := range r.Schema {
			key := path + " " + routeros.SnakeToKebab(name)
			out[key] = out[key] || s.Sensitive
		}
	}
	return out
})

// secretArg tells whether the value of an argument is a secret. For one that the
// provider has, a person has decided, and for the others the name does.
func secretArg(path, arg string) bool {
	if sensitive, ok := providerSecrets()[path+" "+arg]; ok {
		return sensitive || reSecretArg.MatchString(arg)
	}
	return reSecretName.MatchString(strings.NewReplacer(".", "_", "-", "_").Replace(arg))
}

// reMasked is what RouterOS shows of a value that the login may not read.
var reMasked = regexp.MustCompile(`^\*{3,}$`)

// holdsSecret names a secret that an item has, or "".
func holdsSecret(path string, it map[string]string) string {
	for arg, v := range it {
		if v != "" && !strings.HasPrefix(arg, ".") && (secretArg(path, arg) || reMasked.MatchString(v)) {
			return arg
		}
	}
	return ""
}

// ownInstead tells whether the probe adds an item rather than changing this one. Where
// menus/ does not have the menu it tries to: without an add the menu stays unknown.
func (p *prober) ownInstead(path string, it map[string]string) bool {
	m, known := p.menus[path]
	return (m.has("add") || !known) && holdsSecret(path, it) != ""
}

// changedSecret says what became of a secret, without a value in it.
func changedSecret(old, now string) error {
	switch {
	case now == "":
		return errors.New("a secret, and the item has none any more; the probe does not write it")
	case reMasked.MatchString(now) || reMasked.MatchString(old):
		return errors.New("a secret of which RouterOS shows only a mask; the probe does not write it")
	}
	return errors.New("a secret, and it is another one now; the probe does not write it")
}

// sameAsBefore tells whether an argument has the value that it had. RouterOS makes the
// private key of a WireGuard interface with any bits, and from the first change of the
// interface on, also of its mtu, shows it with five of them as X25519 sets them (measured on
// 7.24.8, 7.25.3 and 7.26rc4): the same number, with the same public key.
func sameAsBefore(path, arg, before, now string) bool {
	wireguard := (path == "/interface/wireguard" || path == "/interface/wireguard/peers") && arg == "private-key"
	return before == now || wireguard && sameKey(before, now)
}

// sameKey tells whether two private keys of X25519 are the same number: it sets five of
// the bits itself (RFC 7748, 5).
func sameKey(a, b string) bool {
	clamp := func(s string) string {
		k, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(k) != 32 {
			return ""
		}
		k[0] &= 248
		k[31] = k[31]&127 | 64
		return string(k)
	}
	return clamp(a) != "" && clamp(a) == clamp(b)
}

// identity is the name of the router.
func (p *prober) identity(ctx context.Context) (string, error) {
	rows, _, err := p.r.run(ctx, "/system/identity/print")
	if err != nil {
		return "", err
	}
	if len(rows) != 1 || rows[0]["name"] == "" {
		return "", errors.New("the router does not say its name")
	}
	return rows[0]["name"], nil
}
