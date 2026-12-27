package bot

import (
	"context"
	"encoding/json"

	"github.com/garamsh/garam/lib/grn"
)

// Declare places raw on g under id, or under an identifier it draws
// where id is empty, answering the declaration and whether it was new
// (ADR-0187). raw is refused unless ParseDeclaredObject admits it, and
// nothing refused reaches declarations. A Bot that names no
// spec.workspaceStart or spec.workspaceRestart keeps the one the
// declaration it replaces holds (interface 1's START-1 and PLUG-3), and
// each of its spec.plugins that names a tag is pinned to the tag's
// digest by resolver (garam-bot ADR 0098 decision 2). A cluster's Bot
// that names a subscription is ErrClusterSubscription. Each of checks
// is asked of the object so admitted, the one about to be written, and
// the first that refuses it refuses the write. reach is asked of it
// beside the declaration it replaces, as the write finds that one. A
// Bot that states spec.permissions.internet is ErrInternetStated.
func Declare(ctx context.Context, declarations DeclarationStore, resolver PluginResolver, g grn.GRN, id string, raw []byte,
	reach Reach, checks ...func(json.RawMessage) error) (Declaration, bool, error) {
	if id == "" {
		drawn, err := NewDeclarationID()
		if err != nil {
			return Declaration{}, false, err
		}
		id = drawn
	}
	if err := CheckDeclarationID(id); err != nil {
		return Declaration{}, false, err
	}
	raw, err := resolvePlugins(ctx, resolver, g, raw)
	if err != nil {
		return Declaration{}, false, err
	}
	object, err := ParseDeclaredObject(raw)
	if err != nil {
		return Declaration{}, false, err
	}
	stated, err := statesInternet(object)
	if err != nil {
		return Declaration{}, false, err
	}
	if stated {
		return Declaration{}, false, ErrInternetStated
	}
	if object, err = keepWords(ctx, declarations, g, id, object); err != nil {
		return Declaration{}, false, err
	}
	if err := checkClusterAuth(g, object.JSON()); err != nil {
		return Declaration{}, false, err
	}
	for _, check := range checks {
		if err := check(object.JSON()); err != nil {
			return Declaration{}, false, err
		}
	}
	return declarations.Declare(ctx, g, id, object, func(held json.RawMessage) error {
		return reach.Admit(held, object.JSON())
	})
}
