package bot

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Declare places raw on g under id, or under an identifier it draws
// where id is empty, answering the declaration and whether it was new
// (ADR-0187). raw is refused unless ParseDeclaredObject admits it, and
// nothing refused reaches declarations. A namespace that is not empty
// is the one namespace the object may name: the default cluster's
// connector applies an object in no other. A Bot that names no
// spec.workspaceStart or spec.workspaceRestart keeps the one the
// declaration it replaces holds (interface 1's START-1 and PLUG-3), and
// each of its spec.plugins that names a tag is pinned to the tag's
// digest by resolver (garam-bot ADR 0098 decision 2). Each of checks
// is asked of the object so admitted, the one about to be written, and
// the first that refuses it refuses the write.
func Declare(ctx context.Context, declarations DeclarationStore, resolver PluginResolver, g grn.GRN, id, namespace string, raw []byte, checks ...func(json.RawMessage) error) (Declaration, bool, error) {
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
	if namespace != "" && object.Namespace() != namespace {
		return Declaration{}, false, errorx.Wrap(ErrDeclaredObjectInvalid,
			"metadata.namespace is "+strconv.Quote(object.Namespace())+", and this instance's is "+strconv.Quote(namespace))
	}
	if object, err = keepWords(ctx, declarations, g, id, object); err != nil {
		return Declaration{}, false, err
	}
	for _, check := range checks {
		if err := check(object.JSON()); err != nil {
			return Declaration{}, false, err
		}
	}
	return declarations.Declare(ctx, g, id, object)
}
