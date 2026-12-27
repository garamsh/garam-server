package bot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrInternetStated refuses a declaration that says how far its bot
// reaches: the organization's setting decides it (ADR-0431 decision 4).
var ErrInternetStated = errorx.New(errorx.KindInvalidArgument,
	"spec.permissions.internet is the organization's botInternet setting, not the bot's")

// ErrServerUnlisted refuses a declaration that names a server a
// Listed organization's bots do not reach (ADR-0431 decision 4).
var ErrServerUnlisted = errorx.New(errorx.KindInvalidArgument,
	"the declaration names a server whose host is not among the organization's botHosts")

// internetListed is interface 1's permissions.internet for a bot that
// reaches permissions.egress alone (INET-1).
const internetListed = "Listed"

// Reach is how far an organization lets the bots on its clusters go
// (ADR-0431 decision 3). The zero value is the open internet.
type Reach struct {
	// Listed keeps the bots to Hosts.
	Listed bool
	Hosts  []string
	// Own are garam's own hosts, whose servers a Listed bot's tools
	// and services may name beside Hosts.
	Own []string
}

// HandOut is object as a connector is given it under r (ADR-0431
// decision 4). Where r is Listed a Bot is Listed too, with those of its
// own hosts that are in r, or all of r's where it names none; each of
// its screen targets keeps only the hosts in r; and a tool or service
// whose server r does not reach is left out. Anything else is answered
// as it stands, and so is the stored declaration, so turning r back
// restores all of it.
func (r Reach) HandOut(object json.RawMessage) (json.RawMessage, error) {
	if !r.Listed || len(object) == 0 {
		return object, nil
	}
	var parsed declaredObject
	decoder := json.NewDecoder(bytes.NewReader(object))
	decoder.UseNumber()
	if err := decoder.Decode(&parsed); err != nil {
		return nil, errorx.Wrap(err, "decode a declared object", errorx.KindInternal)
	}
	if parsed.Kind != BotKind {
		return object, nil
	}
	permissions, _ := parsed.Spec["permissions"].(map[string]any)
	if permissions == nil {
		permissions = map[string]any{}
		parsed.Spec["permissions"] = permissions
	}
	permissions["internet"] = internetListed
	permissions["egress"] = r.narrow(permissions["egress"])
	for _, field := range serverFields {
		r.keepReached(permissions, field)
	}
	targets, _ := parsed.Spec["screenTargets"].([]any)
	for _, entry := range targets {
		if target, ok := entry.(map[string]any); ok && target["hosts"] != nil {
			target["hosts"] = r.listed(target["hosts"])
		}
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return nil, errorx.Wrap(err, "encode a declared object", errorx.KindInternal)
	}
	return out, nil
}

// narrow is the egress list of a Bot whose own is named, under r.
func (r Reach) narrow(named any) []any {
	if own, _ := named.([]any); len(own) > 0 {
		return r.listed(named)
	}
	out := []any{}
	for _, host := range slices.Sorted(slices.Values(r.Hosts)) {
		out = append(out, map[string]any{"host": host})
	}
	return out
}

// listed are the entries of a host list whose host is in r.
func (r Reach) listed(entries any) []any {
	out := []any{}
	all, _ := entries.([]any)
	for _, entry := range all {
		permission, _ := entry.(map[string]any)
		if host, _ := permission["host"].(string); slices.Contains(r.Hosts, host) {
			out = append(out, entry)
		}
	}
	return out
}

// serverFields are the lists of spec.permissions whose entries name a
// server the place dials for the bot.
var serverFields = []string{"tools", "services"}

// unreached is the first host entry has the place dial that r does not
// reach: its server's, or its federated credential's token endpoint's.
func (r Reach) unreached(entry any) (string, bool) {
	named, _ := entry.(map[string]any)
	federated, _ := named["federated"].(map[string]any)
	for _, address := range []any{named["server"], federated["tokenURL"]} {
		raw, _ := address.(string)
		if raw == "" {
			continue
		}
		host := raw
		if u, err := url.Parse(raw); err == nil {
			host = u.Hostname()
		}
		if !slices.Contains(r.Hosts, host) && !slices.Contains(r.Own, host) {
			return host, true
		}
	}
	return "", false
}

// keepReached leaves out of permissions[field] each entry r does not
// reach, and the list where none is left.
func (r Reach) keepReached(permissions map[string]any, field string) {
	all, ok := permissions[field].([]any)
	if !ok {
		return
	}
	kept := slices.DeleteFunc(slices.Clone(all), func(entry any) bool {
		_, out := r.unreached(entry)
		return out
	})
	if len(kept) == len(all) {
		return
	}
	if len(kept) == 0 {
		delete(permissions, field)
		return
	}
	permissions[field] = kept
}

// Admit is ErrServerUnlisted, naming the host, where r is Listed and
// object is a Bot with a tool or service, new or changed since held,
// whose server r does not reach. held is the declaration object
// replaces, nil for a new one. An entry held already is left to
// HandOut, so that a bot whose entry the list no longer holds can
// still be changed.
func (r Reach) Admit(held, object json.RawMessage) error {
	if !r.Listed {
		return nil
	}
	before := map[string]bool{}
	if len(held) > 0 {
		var parsed declaredObject
		if err := json.Unmarshal(held, &parsed); err != nil {
			return errorx.Wrap(err, "decode a held object", errorx.KindInternal)
		}
		permissions, _ := parsed.Spec["permissions"].(map[string]any)
		for _, field := range serverFields {
			all, _ := permissions[field].([]any)
			for _, entry := range all {
				before[dialled(field, entry)] = true
			}
		}
	}
	var parsed declaredObject
	if err := json.Unmarshal(object, &parsed); err != nil {
		return errorx.Wrap(err, "decode a declared object", errorx.KindInternal)
	}
	if parsed.Kind != BotKind {
		return nil
	}
	permissions, _ := parsed.Spec["permissions"].(map[string]any)
	for _, field := range serverFields {
		all, _ := permissions[field].([]any)
		for _, entry := range all {
			if host, out := r.unreached(entry); out && !before[dialled(field, entry)] {
				return errorx.Wrap(ErrServerUnlisted, fmt.Sprintf("spec.permissions.%s names the host %q", field, host))
			}
		}
	}
	return nil
}

// dialled is what makes an entry of field the one it was: its name and
// each address the place dials for it.
func dialled(field string, entry any) string {
	named, _ := entry.(map[string]any)
	federated, _ := named["federated"].(map[string]any)
	return fmt.Sprintf("%q %q %q %q", field, named["name"], named["server"], federated["tokenURL"])
}

// HandsOutDifferently reports whether a connector given object under r
// is given something else under after.
func (r Reach) HandsOutDifferently(after Reach, object json.RawMessage) (bool, error) {
	was, err := r.HandOut(object)
	if err != nil {
		return false, err
	}
	is, err := after.HandOut(object)
	if err != nil {
		return false, err
	}
	return !bytes.Equal(was, is), nil
}

// statesInternet reports whether object says how far its bot reaches.
func statesInternet(object DeclaredObject) (bool, error) {
	var parsed struct {
		Spec struct {
			Permissions struct {
				Internet *string `json:"internet"`
			} `json:"permissions"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(object.JSON(), &parsed); err != nil {
		return false, errorx.Wrap(err, "decode a declared object", errorx.KindInternal)
	}
	return parsed.Spec.Permissions.Internet != nil, nil
}
