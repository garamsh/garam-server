package bot

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrInternetStated refuses a declaration that says how far its bot
// reaches: the organization's setting decides it (ADR-0431 decision 4).
var ErrInternetStated = errorx.New(errorx.KindInvalidArgument,
	"spec.permissions.internet is the organization's botInternet setting, not the bot's")

// internetListed is interface 1's permissions.internet for a bot that
// reaches permissions.egress alone (INET-1).
const internetListed = "Listed"

// Reach is how far an organization lets the bots on its clusters go
// (ADR-0431 decision 3). The zero value is the open internet.
type Reach struct {
	// Listed keeps the bots to Hosts.
	Listed bool
	Hosts  []string
}

// HandOut is object as a connector is given it under r (ADR-0431
// decision 4). Where r is Listed a Bot is Listed too, with those of its
// own hosts that are in r, or all of r's where it names none. Anything
// else is answered as it stands, and so is the stored declaration.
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
	out, err := json.Marshal(parsed)
	if err != nil {
		return nil, errorx.Wrap(err, "encode a declared object", errorx.KindInternal)
	}
	return out, nil
}

// narrow is the egress list of a Bot whose own is named, under r.
func (r Reach) narrow(named any) []any {
	out := []any{}
	own, _ := named.([]any)
	if len(own) == 0 {
		for _, host := range slices.Sorted(slices.Values(r.Hosts)) {
			out = append(out, map[string]any{"host": host})
		}
		return out
	}
	for _, entry := range own {
		permission, _ := entry.(map[string]any)
		if host, _ := permission["host"].(string); slices.Contains(r.Hosts, host) {
			out = append(out, entry)
		}
	}
	return out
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
