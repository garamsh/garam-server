package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// workspaceStartField is the Bot's spec field that carries an owner's
// or administrator's word to start a workspace its place stopped on its
// own (interface 1's START-1, release 0.13.0; garam-bot ADR 0093).
const workspaceStartField = "workspaceStart"

// ErrWorkspaceNotStoppedByPlace answers a start asked for a bot whose
// availability names no reason a start is for: its workspace is not
// one its place stopped on its own.
var ErrWorkspaceNotStoppedByPlace = errorx.New(errorx.KindFailedPrecondition,
	"the bot's workspace is not one its place stopped on its own")

// workspaceStartReasons are the availability reasons a start may be
// asked for: a workspace its place stopped for its egress, and a
// default-cluster Machine its manager stopped because it filled its
// disk, which the manager stops again, saying so, while the disk is
// still full (garam#2941).
var workspaceStartReasons = []string{ReasonEgressLimit, ReasonDiskFull}

// StartsWorkspace reports whether a start may be asked for a bot judged
// with reason.
func StartsWorkspace(reason string) bool {
	return slices.Contains(workspaceStartReasons, reason)
}

// StartWorkspace writes at as the workspace start of the live Bot
// declaration id on g, the next generation of it, which has the place
// start the workspace it stopped on its own once (START-1). The time is
// whole seconds, as the cluster keeps it, cut down so a stop in the same
// second is never taken for one before the word.
func StartWorkspace(ctx context.Context, declarations DeclarationStore, g grn.GRN, id string, at time.Time) (Declaration, error) {
	held, err := declarations.GetDeclaration(ctx, g, id)
	if err != nil {
		return Declaration{}, err
	}
	if held.Object.Kind() != BotKind {
		return Declaration{}, ErrDeclarationNotFound
	}
	value, err := json.Marshal(at.UTC().Truncate(time.Second).Format(time.RFC3339))
	if err != nil {
		return Declaration{}, errorx.Wrap(err, "encode a workspace start", errorx.KindInternal)
	}
	object, err := withWorkspaceStart(held.Object, value)
	if err != nil {
		return Declaration{}, err
	}
	d, _, err := declarations.Declare(ctx, g, id, object)
	return d, err
}

// keepWorkspaceStart answers object with the workspace start the live
// declaration id on g holds, where object is a Bot that names none: a
// write by a hand that does not know the field keeps a word not yet
// acted on (START-1).
func keepWorkspaceStart(ctx context.Context, declarations DeclarationStore, g grn.GRN, id string, object DeclaredObject) (DeclaredObject, error) {
	if object.Kind() != BotKind {
		return object, nil
	}
	if _, named := workspaceStartOf(object); named {
		return object, nil
	}
	held, err := declarations.GetDeclaration(ctx, g, id)
	if errors.Is(err, ErrDeclarationNotFound) {
		return object, nil
	}
	if err != nil {
		return DeclaredObject{}, err
	}
	value, named := workspaceStartOf(held.Object)
	if !named || held.Object.Kind() != BotKind {
		return object, nil
	}
	return withWorkspaceStart(object, value)
}

// workspaceStartOf answers the workspace start object's spec names.
func workspaceStartOf(object DeclaredObject) (json.RawMessage, bool) {
	var parsed struct {
		Spec map[string]json.RawMessage `json:"spec"`
	}
	if json.Unmarshal(object.JSON(), &parsed) != nil {
		return nil, false
	}
	value, ok := parsed.Spec[workspaceStartField]
	return value, ok
}

// withWorkspaceStart answers object with value as its spec's workspace
// start, admitted again as any declared object is.
func withWorkspaceStart(object DeclaredObject, value json.RawMessage) (DeclaredObject, error) {
	var parsed map[string]any
	decoder := json.NewDecoder(bytes.NewReader(object.JSON()))
	decoder.UseNumber()
	if err := decoder.Decode(&parsed); err != nil {
		return DeclaredObject{}, errorx.Wrap(err, "decode a declared object", errorx.KindInternal)
	}
	spec, ok := parsed["spec"].(map[string]any)
	if !ok {
		return DeclaredObject{}, errorx.Wrap(ErrDeclaredObjectInvalid, "the object has no spec")
	}
	spec[workspaceStartField] = value
	raw, err := json.Marshal(parsed)
	if err != nil {
		return DeclaredObject{}, errorx.Wrap(err, "encode a declared object", errorx.KindInternal)
	}
	return ParseDeclaredObject(raw)
}
