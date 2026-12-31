package letter

import (
	"bytes"
	"slices"
	"strings"

	"github.com/emersion/go-msgauth/dkim"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// maxSignatures bounds the signatures that are checked, and so the
// lookups one email asks for.
const maxSignatures = 5

// Signed is what garam's own check of the signatures learned
// (ADR-0476 decision 9).
type Signed struct {
	// Known says that the sender is the From address.
	Known bool
	// Covers holds, in lower case, the header fields the signatures that
	// make the sender known cover, all that the email has of each.
	Covers map[string]bool
	// Later says that the sender is not known and a key could not be read
	// now, so that the check is worth another try.
	Later bool
}

// Sender checks the signatures of raw, which Read answered l for. own
// holds the addresses of the bot the email is for, and lookup answers
// the TXT records at a name.
func Sender(raw []byte, l Letter, own []string, lookup func(string) ([]string, error)) Signed {
	var out Signed
	if l.fields["from"] != 1 || len(l.From) != 1 {
		return out
	}
	from := strings.ToLower(l.From[0].Address)
	if slices.ContainsFunc(own, func(a string) bool { return strings.EqualFold(a, from) }) {
		return out
	}
	_, host, found := strings.Cut(from, "@")
	domain, err := idna.Lookup.ToASCII(host)
	if !found || err != nil || domain == "" {
		return out
	}
	organizational, err := publicsuffix.EffectiveTLDPlusOne(domain)
	if err != nil {
		organizational = domain
	}
	// Too many signatures leave the ones that were checked.
	all, _ := dkim.VerifyWithOptions(bytes.NewReader(raw),
		&dkim.VerifyOptions{LookupTXT: lookup, MaxVerifications: maxSignatures})
	for _, v := range all {
		if d := strings.ToLower(v.Domain); d != domain && d != organizational {
			continue
		}
		if v.Err != nil {
			out.Later = out.Later || dkim.IsTempFail(v.Err)
			continue
		}
		signed := map[string]int{}
		for _, key := range v.HeaderKeys {
			signed[strings.ToLower(key)]++
		}
		if signed["from"] == 0 {
			continue
		}
		out.Known = true
		if out.Covers == nil {
			out.Covers = map[string]bool{}
		}
		for _, name := range covered {
			if n := l.fields[name]; n > 0 && signed[name] >= n {
				out.Covers[name] = true
			}
		}
	}
	out.Later = out.Later && !out.Known
	return out
}
