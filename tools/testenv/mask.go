package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
)

// The job log of a public repository is public. masker takes credentials out
// of what check prints there: the values of environment variables named like
// one, the values of keys named like one (a private key, a password) in
// JSON, HCL, a diff or RouterOS's =key=value, PEM private keys,
// Authorization headers, and passwords in URLs. It knows the forms, not the
// secrets, so it hides a word too many now and then.
type masker struct{ values *strings.Replacer }

const masked = "***"

var (
	reSecretEnv = regexp.MustCompile(`(?i)PASSWORD|PASSPHRASE|PASSWD|TOKEN|SECRET|CREDENTIAL|(API|ACCESS|PRIVATE)_?KEY`)

	secretName = `[\w.-]*(?:password|passwd|passphrase|secrets?|token|psk|trap[-_]community|` +
		`(?:private|shared|preshared|psk|transmit|auth|authentication|md5|reconfigure|protection|user|access|api|encryption)[-_]?key|` +
		`static[-_]key[-_]\d)(?:\.\d+)?` // .0: an element of a list, in the state
	// A key, its closing quote (escaped in JSON inside a string), and the
	// separator.
	reSecretKey = regexp.MustCompile(`(?i)(` + secretName + `)(\\*["'` + "`" + `])?(\s*[:=]\s*)`)
	// The same in a word, after a tab.
	reTabKey = regexp.MustCompile(`(?i)\t\S*?` + secretName + `\\*["'` + "`" + `]?[:=]`)
	// A value that ends with a key, maybe with the separator too, and a separator after it.
	reKeyEnd = regexp.MustCompile(`(?i)` + secretName + `\\*["'` + "`" + `]?([:=])?$`)
	reSep    = regexp.MustCompile(`^\s*[:=]\s*`)
	// A word of an API sentence, which starts with a separator of its own.
	reNextAPIWord = regexp.MustCompile(`^\s+=[\w.-]+=`)
	reSpace       = regexp.MustCompile(`^\s*`)
	// The message of a failed resource.TestCheckResourceAttr.
	reSecretAttr = regexp.MustCompile(`(?i)Attribute '` + secretName + `' `)
	// The message of validation.StringLenBetween.
	reSecretGot = regexp.MustCompile(`(?i)(\bexpected length of ` + secretName + ` to be .*?, got )(.+)$`)
	reQuoted    = regexp.MustCompile(`"(?:\\.|[^"\\])*"`)
	reQuote     = regexp.MustCompile(`^\\*["'` + "`" + `]`)
	reHarmless  = regexp.MustCompile(`^(?:(?:true|false|yes|no|null|nil|<nil>)(?:[\s,;)}\]]|$)|\((?:sensitive|known after))`)
	reHeredoc   = regexp.MustCompile(`^<<[-~]?"?([\pL\pN_-]+)`)
	reAPIWord   = regexp.MustCompile(` =[\w.-]+=`)
	// What may follow the word that ends a heredoc: in a plan, the new value.
	reHeredocEnd = regexp.MustCompile(`^\s*(?:->\s*(?:null|\((?:known after apply|sensitive value)\))\s*)?(?:# forces replacement\s*)?$`)
	reAPIQuote   = regexp.MustCompile(`\\*["']=$`)
	reArrow      = regexp.MustCompile(`^\s*->\s*`)
	// A line of go test, which is in no value.
	reTestLine = regexp.MustCompile(`^\s*(?:--- (?:PASS|FAIL|SKIP): |=== (?:RUN|PAUSE|CONT|NAME) |[\w./-]+\.go:\d+: )`)

	rePEMBegin = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	rePEMEnd   = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	// A line of a PEM block, in a diff or a quoted string too.
	rePEMLine = regexp.MustCompile(`^[\s"'+|-]*(?:[A-Za-z0-9+/=]*|(?:Proc-Type|DEK-Info): .*)(?:\\[nr])*[\s"',+]*$`)

	reAuthHeader = regexp.MustCompile(`(?i)\bauthorization(?:\\*")?\s*[:=]\s*`)
	reAuthScheme = regexp.MustCompile(`\b(Basic|Bearer)\s+[A-Za-z0-9+/=_.~-]{6,}`)
	reUserinfo   = regexp.MustCompile(`(://[^/\s:@"]*:)[^/\s"]+@`)
)

// newMasker takes the environment the tests run with.
func newMasker(env []string) *masker {
	var values []string
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if !reSecretEnv.MatchString(k) {
			continue
		}
		for _, l := range strings.Split(v, "\n") { // a PEM block has several
			// A shorter one would match everywhere; the password of a
			// router is one all the same.
			if len(l) >= 6 || l != "" && (k == "ROS_PASSWORD" || k == "MIKROTIK_PASSWORD") {
				values = append(values, l)
			}
		}
	}
	// The longest first: one may be the start of another.
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	var pairs []string
	for _, v := range values {
		pairs = append(pairs, v, masked)
	}
	return &masker{values: strings.NewReplacer(pairs...)}
}

// checkMasker is the masker for the environment of check.
func checkMasker() *masker { return newMasker(os.Environ()) }

// text masks text of one or more lines.
func (m *masker) text(s string) string {
	return strings.Join(m.lines(strings.Split(s, "\n")), "\n")
}

// lines masks lines that follow each other, and returns as many: a value or
// a PEM block may go over several.
func (m *masker) lines(in []string) []string {
	out := make([]string, len(in))
	inPEM := false
	open, openIndent := "", 0 // a value that goes on, see maskKeys
	// Of a block: its first line is still to come, and it has its lines no
	// further in than the line it starts on, so only a bracket ends it.
	openFirst, openFlat := false, false
	for i, l := range in {
		l = strings.ReplaceAll(l, "\u00a0", " ") // a diff of go-cmp has them
		text := strings.TrimLeft(l, " \t+~-")
		indent := len(l) - len(text)
		if open != "" {
			after, isWord := strings.CutPrefix(text, open)
			goesOn := !isWord || !reHeredocEnd.MatchString(after)
			if open == "{" {
				if openFirst && text != "" {
					// The first line shows if the block is indented.
					openFirst = false
					openFlat = indent <= openIndent
				}
				closes := text != "" && strings.ContainsAny(text[:1], ")]}")
				goesOn = text == "" || indent > openIndent || text[0] == '"' || openFlat && !closes
			}
			if goesOn && !reTestLine.MatchString(l) {
				out[i] = masked
				continue
			}
			open = ""
		}
		if inPEM {
			if end := rePEMEnd.FindStringIndex(l); end != nil {
				inPEM, l = false, masked+l[end[1]:]
			} else if rePEMLine.MatchString(l) {
				out[i] = masked
				continue
			}
			inPEM = false // a block without an end
		}
		l, inPEM = maskPEM(l)
		l, open = maskKeys(l)
		openIndent, openFirst, openFlat = indent, true, false
		if reSecretAttr.MatchString(l) {
			l = reQuoted.ReplaceAllString(l, `"`+masked+`"`)
		}
		l = reSecretGot.ReplaceAllString(l, "${1}"+masked)
		l = maskAuth(l)
		l = reUserinfo.ReplaceAllString(l, "${1}"+masked+"@")
		out[i] = m.values.Replace(l)
	}
	return out
}

// maskPEM masks the private keys in a line. open says that one goes on in
// the next line.
func maskPEM(l string) (_ string, open bool) {
	var b strings.Builder
	for {
		begin := rePEMBegin.FindStringIndex(l)
		if begin == nil {
			b.WriteString(l)
			return b.String(), false
		}
		b.WriteString(l[:begin[0]] + masked)
		l = l[begin[1]:]
		end := rePEMEnd.FindStringIndex(l)
		if end == nil {
			return b.String(), true
		}
		l = l[end[1]:]
	}
}

// maskKeys masks the values of secret keys in a line. open says how a value
// goes on in the next lines: "{" for a block, or the word that ends a
// heredoc.
func maskKeys(l string) (_ string, open string) {
	var b strings.Builder
	sentence, hidden := false, false
	for {
		m := reSecretKey.FindStringSubmatchIndex(l)
		if sentence { // up to the next key
			end := len(l)
			if m != nil {
				end = m[0]
			}
			if q := strings.IndexAny(l[:end], "\"'`([{"); q >= 0 {
				b.WriteString(l[:q] + masked)
				return b.String(), ""
			}
		}
		if m == nil {
			b.WriteString(l)
			return b.String(), ""
		}
		k := secretKey{before: l[:m[2]], quoted: m[4] >= 0, sep: l[m[6]:m[7]]}
		b.WriteString(l[:m[1]])
		l = l[m[1]:]
		if !hidden && k.sentence(l) { // no prose after a secret
			sentence = true
			continue
		}
		for {
			text, n, open := k.maskValue(l)
			hidden = hidden || strings.Contains(text, masked)
			b.WriteString(text)
			value := l[:n]
			l = l[n:]
			if open != "" {
				return b.String(), open
			}
			// The value took the next key: "a -> secret = b", "a;secret= b".
			if key := reKeyEnd.FindStringSubmatch(value); key != nil && !reNextAPIWord.MatchString(l) {
				sep := reSep.FindString(l)
				if sep == "" && key[len(key)-1] != "" {
					sep = reSpace.FindString(l)
				}
				if sep != "" {
					b.WriteString(sep)
					l = l[len(sep):]
					continue
				}
			}
			arrow := reArrow.FindString(l) // the new value in a plan
			if arrow == "" {
				break
			}
			b.WriteString(arrow)
			l = l[len(arrow):]
		}
	}
}

// secretKey is what stands around a key whose value is masked.
type secretKey struct {
	before string // it
	quoted bool   // the key itself, as in JSON
	sep    string // with the spaces around it
}

// sentence tells if v is not a value, as in "password: must be longer". Then
// only what it quotes or has in brackets is masked, and all after that.
func (k secretKey) sentence(v string) bool {
	v = strings.TrimSpace(v)
	return !k.quoted && !strings.HasSuffix(k.before, "=") && strings.TrimSpace(k.sep) != k.sep && strings.Contains(k.sep, ":") &&
		strings.ContainsAny(v, " \t") && !strings.ContainsAny(v[:1], "\\\"'`([{<") && !strings.ContainsAny(v[len(v)-1:], "([{")
}

// maskValue returns what to print for the value v starts with, and its
// length; open as in maskKeys.
func (k secretKey) maskValue(v string) (text string, n int, open string) {
	trimmed := strings.TrimSpace(v)
	spaced := strings.TrimSpace(k.sep) != k.sep
	switch {
	case trimmed == "" || reHarmless.MatchString(v):
		return "", 0, ""
	case reHeredoc.MatchString(v):
		return masked, len(v), reHeredoc.FindStringSubmatch(v)[1]
	case strings.HasSuffix(trimmed, "{") || strings.HasSuffix(trimmed, "(") || strings.HasSuffix(trimmed, "["):
		return masked, len(v), "{"
	}
	if q := reQuote.FindString(v); q != "" {
		end := closingQuote(v[len(q):], q)
		if end == 0 {
			return q + q, 2 * len(q), "" // empty
		}
		if end < 0 {
			return q + masked, len(v), ""
		}
		return q + masked + q, end + 2*len(q), ""
	}
	n = len(v)
	switch {
	case strings.HasSuffix(k.before, "="): // =key=value, a word of the API
		if q := reAPIQuote.FindString(k.before); q != "" {
			if end := closingQuote(v, q[:len(q)-1]); end >= 0 {
				n = end
			}
		} else if next := reAPIWord.FindStringIndex(v); next != nil {
			n = next[0]
		}
	case strings.ContainsAny(v[:1], "[{"):
	case k.quoted: // a number in JSON
		if end := strings.IndexAny(v, ",}]"); end >= 0 {
			n = end
		}
	case !spaced: // up to the next word; a tab is part of the value, unless another key follows it
		if end := strings.IndexByte(v, ' '); end >= 0 {
			n = end
		}
		word := v[:n]
		if rest := strings.TrimLeft(v[n:], " "); strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, "=") {
			word += rest[:1]
		}
		if next := reTabKey.FindStringIndex(word); next != nil {
			n = next[0]
		}
	}
	return masked, n, ""
}

// closingQuote returns where the string s, opened by q, ends, or -1. q may
// have backslashes, in JSON that is itself in a string.
func closingQuote(s, q string) int {
	escapes := len(q) - 1
	run := 0
	for i := range len(s) {
		switch s[i] {
		case '\\':
			run++
			continue
		case q[escapes]:
			if run%(2*(escapes+1)) == escapes {
				return i - escapes
			}
		}
		run = 0
	}
	return -1
}

// maskAuth masks Authorization headers, whatever their scheme.
func maskAuth(l string) string {
	if m := reAuthHeader.FindStringIndex(l); m != nil {
		head, v := l[:m[1]], l[m[1]:]
		n := len(v)
		if q := reQuote.FindString(v); q != "" {
			head, v = head+q, v[len(q):]
			if n = closingQuote(v, q); n < 0 {
				n = len(v)
			}
		} else if strings.HasPrefix(v, "[") { // a Go map
			if end := strings.Index(v, "]"); end >= 0 {
				head, v, n = head+"[", v[1:], end-1
			}
		}
		if n > 0 {
			l = head + masked + v[n:]
		}
	}
	return reAuthScheme.ReplaceAllString(l, "${1} "+masked)
}
