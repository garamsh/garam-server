package orgexport

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/garamsh/garam-server/platform/internal/blob"
)

// delete has the store delete objects and forgets those it did. What
// remains is deleted at a later pass.
func (s *service) delete(ctx context.Context, objects []string) error {
	err := s.store.Delete(ctx, objects)
	var some *blob.NotDeletedError
	if errors.As(err, &some) {
		slog.WarnContext(ctx, "objects of a company's file are left to the next pass", slog.String("error", err.Error()))
		objects = slices.DeleteFunc(slices.Clone(objects), func(o string) bool { return slices.Contains(some.Names, o) })
	} else if err != nil {
		return err
	}
	return s.rows.Deleted(ctx, objects)
}
