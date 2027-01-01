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

// ErrWorkspaceNotStopped answers a start asked for a bot nobody stopped
// and whose availability names no reason a start is for: its workspace
// is not one its place stopped on its own.
var ErrWorkspaceNotStopped = errorx.New(errorx.KindFailedPrecondition,
	"nobody stopped the bot, and its place did not stop its workspace on its own")

// workspaceStartReasons are the availability reasons a start may be
// asked for: a workspace its place stopped for its egress, and a
// Machine its manager stopped because it filled its disk, which the manager stops again, saying so, while the disk is
// still full (garam#2941).
var workspaceStartReasons = []string{ReasonEgressLimit, ReasonDiskFull}

// StartsWorkspace reports whether a start may be asked for a bot judged
// with reason that nobody stopped.
func StartsWorkspace(reason string) bool {
	return slices.Contains(workspaceStartReasons, reason)
}

// StartWorkspace writes at as the workspace start of the live Bot
// declaration id on g, its next generation: the word that runs a bot
// StopWorkspace stopped (PAUSE-1), and that has its place start once a
// workspace it stopped on its own (START-1). The time is whole seconds,
// as the cluster keeps it, cut down so a stop by the place in the same
// second is never taken for one before the word, and later than the
// stop this word ends.
func StartWorkspace(ctx context.Context, declarations DeclarationStore, releases DefinitionsReleases, g grn.GRN,
	id string, at time.Time,
) (Declaration, error) {
	held, err := heldBot(ctx, declarations, g, id)
	if err != nil {
		return Declaration{}, err
	}
	spec, err := pauseOf(held)
	if err != nil {
		return Declaration{}, err
	}
	if spec.Paused() {
		if next := spec.WorkspaceStop.Add(time.Second); at.Before(next) {
			at = next
		}
	}
	return writeWord(ctx, declarations, releases, declarationsNeed, held, workspaceStartField, at)
}

// words are the Bot's spec fields that carry someone's word for its
// place: a start (START-1), a stop (PAUSE-1) and a restart (PLUG-3). A
// write that does not name one keeps the value held.
var words = []string{workspaceStartField, workspaceStopField, workspaceRestartField}

// heldBot answers the live declaration id on g, where it is a Bot.
func heldBot(ctx context.Context, declarations DeclarationStore, g grn.GRN, id string) (Declaration, error) {
	held, err := declarations.GetDeclaration(ctx, g, id)
	if err != nil {
		return Declaration{}, err
	}
	if held.Object.Kind() != BotKind {
		return Declaration{}, ErrDeclarationNotFound
	}
	return held, nil
}

// writeWord writes at, in whole seconds, as the Bot's spec field of
// held, a live declaration, as its next generation, on a place that
// carries what the word needs.
func writeWord(ctx context.Context, declarations DeclarationStore, releases DefinitionsReleases, needs releaseNeed,
	held Declaration, field string, at time.Time,
) (Declaration, error) {
	g := held.Instance
	if err := requireRelease(ctx, releases, g, needs); err != nil {
		return Declaration{}, err
	}
	value, err := json.Marshal(at.UTC().Truncate(time.Second).Format(time.RFC3339))
	if err != nil {
		return Declaration{}, errorx.Wrap(err, "encode "+field, errorx.KindInternal)
	}
	raw, err := withSpecField(held.Object.JSON(), field, value)
	if err != nil {
		return Declaration{}, err
	}
	object, err := ParseDeclaredObject(raw)
	if err != nil {
		return Declaration{}, err
	}
	if err := checkClusterAuth(g, object.JSON()); err != nil {
		return Declaration{}, err
	}
	d, _, err := declarations.Declare(ctx, g, held.ID, object)
	return d, err
}

// keepWords answers object with each word the live declaration id on g
// holds and object, a Bot, does not name: a write by a hand that does
// not know the field keeps a word not yet acted on (START-1, PLUG-3).
func keepWords(ctx context.Context, declarations DeclarationStore, g grn.GRN, id string, object DeclaredObject) (DeclaredObject, error) {
	if object.Kind() != BotKind {
		return object, nil
	}
	var missing []string
	for _, field := range words {
		if _, named := specFieldOf(object.JSON(), field); !named {
			missing = append(missing, field)
		}
	}
	if len(missing) == 0 {
		return object, nil
	}
	held, err := declarations.GetDeclaration(ctx, g, id)
	if errors.Is(err, ErrDeclarationNotFound) {
		return object, nil
	}
	if err != nil {
		return DeclaredObject{}, err
	}
	if held.Object.Kind() != BotKind {
		return object, nil
	}
	raw, kept := object.JSON(), false
	for _, field := range missing {
		value, named := specFieldOf(held.Object.JSON(), field)
		if !named {
			continue
		}
		if raw, err = withSpecField(raw, field, value); err != nil {
			return DeclaredObject{}, err
		}
		kept = true
	}
	if !kept {
		return object, nil
	}
	return ParseDeclaredObject(raw)
}

// specFieldOf answers the value raw's spec names for field.
func specFieldOf(raw []byte, field string) (json.RawMessage, bool) {
	var parsed struct {
		Spec map[string]json.RawMessage `json:"spec"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return nil, false
	}
	value, ok := parsed.Spec[field]
	return value, ok
}

// withSpecField answers raw with value as its spec's field, and with the
// field left out where value is nil. Every number is kept as written.
func withSpecField(raw []byte, field string, value json.RawMessage) ([]byte, error) {
	var parsed map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&parsed); err != nil {
		return nil, errorx.Wrap(err, "decode a declared object", errorx.KindInternal)
	}
	spec, ok := parsed["spec"].(map[string]any)
	if !ok {
		return nil, errorx.Wrap(ErrDeclaredObjectInvalid, "the object has no spec")
	}
	if value == nil {
		delete(spec, field)
	} else {
		spec[field] = value
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return nil, errorx.Wrap(err, "encode a declared object", errorx.KindInternal)
	}
	return out, nil
}
