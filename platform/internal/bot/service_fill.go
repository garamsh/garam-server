package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ReasonServiceNotInstalled is the reason of ErrServiceNotInstalled.
const ReasonServiceNotInstalled = "service_not_installed"

// ErrServiceNotInstalled refuses a Bot naming a service its
// organization has no installed app for, or one whose deployment gives
// a bot no scope (ADR-0431 decision 5).
var ErrServiceNotInstalled = errorx.NewWithReason(errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonServiceNotInstalled},
	"the organization has no installed app that offers a service of this name")

// ErrServiceStated refuses a Bot whose service states a server,
// audience or scope other than garam's (ADR-0431 decision 5).
var ErrServiceStated = errorx.New(errorx.KindInvalidArgument,
	"a service's server, audience and scope are garam's: name the service alone")

// FillServices is raw with the server, audience and scope of each
// entry of a Bot's spec.permissions.services written from the
// deployment of the app the entry names, which place's organization has
// installed (ADR-0431 decision 5). A value that differs is
// ErrServiceStated, save the one the declaration under id already
// holds: it is garam's, written before the deployment changed. What is
// no Bot, names no service or does not parse is answered as it stands,
// for the parser to judge.
func FillServices(ctx context.Context, deployments app.Deployments, installations app.LiveInstallations,
	declarations DeclarationStore, place grn.GRN, id string, raw json.RawMessage) (json.RawMessage, error) {
	var parsed map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&parsed) != nil || parsed["kind"] != BotKind {
		return raw, nil
	}
	entries := serviceEntries(parsed)
	if len(entries) == 0 {
		return raw, nil
	}
	held, err := heldServices(ctx, declarations, place, id)
	if err != nil {
		return nil, err
	}
	for i, e := range entries {
		entry, ok := e.(map[string]any)
		if !ok {
			return raw, nil
		}
		name, ok := entry["name"].(string)
		if !ok {
			return raw, nil
		}
		at := "spec.permissions.services[" + strconv.Itoa(i) + "]"
		deployment, err := deployments.Offered(ctx, installations, grn.Org(place.Organization), name)
		if errors.Is(err, app.ErrDeploymentNotFound) {
			return nil, errorx.Wrap(ErrServiceNotInstalled, at+".name")
		}
		if err != nil {
			return nil, err
		}
		scope := []any{}
		for _, action := range deployment.Scope() {
			scope = append(scope, action)
		}
		for field, ours := range map[string]any{
			"server": deployment.Server(), "audience": deployment.Audience(), "scope": scope,
		} {
			stated, ok := entry[field]
			if ok && !sameServiceValue(stated, ours) && !sameServiceValue(stated, held[name][field]) {
				return nil, errorx.Wrap(ErrServiceStated, at+"."+field)
			}
			entry[field] = ours
		}
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return nil, errorx.Wrap(err, "encode a declared object", errorx.KindInternal)
	}
	return out, nil
}

// serviceEntries are object's spec.permissions.services.
func serviceEntries(object map[string]any) []any {
	spec, _ := object["spec"].(map[string]any)
	permissions, _ := spec["permissions"].(map[string]any)
	entries, _ := permissions["services"].([]any)
	return entries
}

// heldServices are the service entries of the Bot declared on place
// under id, by name; none where there is no such Bot.
func heldServices(ctx context.Context, declarations DeclarationStore, place grn.GRN,
	id string) (map[string]map[string]any, error) {
	held, err := declarations.GetDeclaration(ctx, place, id)
	if errors.Is(err, ErrDeclarationNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var object map[string]any
	if err := json.Unmarshal(held.Object.JSON(), &object); err != nil {
		return nil, errorx.Wrap(err, "decode a stored declaration", errorx.KindInternal)
	}
	out := map[string]map[string]any{}
	for _, e := range serviceEntries(object) {
		entry, _ := e.(map[string]any)
		if name, ok := entry["name"].(string); ok {
			out[name] = entry
		}
	}
	return out, nil
}

// sameServiceValue reports whether two values of a service's member
// say the same: scope is a set, whatever its order.
func sameServiceValue(a, b any) bool {
	left, ok := a.([]any)
	if !ok {
		s, ok := a.(string)
		return ok && s == b
	}
	right, ok := b.([]any)
	return ok && slices.Equal(sortedStrings(left), sortedStrings(right))
}

// sortedStrings are values' strings in order; one that is no string
// reads as the empty one, which no scope holds.
func sortedStrings(values []any) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		s, _ := v.(string)
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}
