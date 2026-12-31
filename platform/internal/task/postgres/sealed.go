package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"strings"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// What the sealed columns hold.
type (
	headSaid struct {
		Title       string       `json:"title"`
		Due         string       `json:"due,omitempty"`
		Origin      string       `json:"origin,omitempty"`
		Status      rules.Status `json:"status"`
		Assignee    string       `json:"assignee"`
		Accountable string       `json:"accountable,omitempty"`
		Next        string       `json:"next,omitempty"`
		RequestedBy string       `json:"requestedBy"`
	}
	moveSaid struct {
		Move     string       `json:"move"`
		Status   rules.Status `json:"status"`
		To       string       `json:"to,omitempty"`
		Note     string       `json:"note,omitempty"`
		Question string       `json:"question,omitempty"`
		// Draft is the digest of what a task was made of, on its first
		// move alone.
		Draft string `json:"draft,omitempty"`
	}
	questionSaid struct {
		Text    string       `json:"text"`
		Buttons []buttonSaid `json:"buttons,omitempty"`
	}
	buttonSaid struct {
		Label string           `json:"label"`
		Kind  rules.ButtonKind `json:"kind"`
		Note  string           `json:"note,omitempty"`
	}
	commentSaid struct {
		Body string `json:"body"`
		// Draft is the digest of the body it was first sent with.
		Draft string `json:"draft,omitempty"`
	}
	answerSaid struct {
		Button *int   `json:"button,omitempty"`
		Words  string `json:"words,omitempty"`
	}
)

// keeping is said with the fields of kept that this build does not know,
// so that a write does not drop what a newer one put there.
func keeping[T headSaid | commentSaid](said T, kept map[string]json.RawMessage) (any, error) {
	raw, err := json.Marshal(said)
	if err != nil {
		return nil, errorx.Wrap(err, "keep what a task says", errorx.KindInternal)
	}
	out := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errorx.Wrap(err, "keep what a task says", errorx.KindInternal)
	}
	known := reflect.TypeFor[T]()
	for i := range known.NumField() {
		name, _, _ := strings.Cut(known.Field(i).Tag.Get("json"), ",")
		delete(kept, name)
	}
	maps.Copy(out, kept)
	return out, nil
}

// taskKey seals and opens what one task holds.
type taskKey struct {
	keys  seal.PageKeys
	owner seal.Owner
	org   grn.GRN
	task  uuid.UUID
}

// place is where a value stands: its column, and the organization with
// the ID of its row.
func (k taskKey) place(column string, row uuid.UUID) seal.Place {
	return seal.Place{Column: column, Row: k.org.String() + " " + row.String()}
}

// writing answers the key the task's writes seal under.
func (k taskKey) writing(ctx context.Context) (*seal.Page, error) {
	return k.keys.Write(ctx, k.owner, k.task.String())
}

func (k taskKey) seal(ctx context.Context, column string, row uuid.UUID, said any) (int32, []byte, error) {
	raw, err := json.Marshal(said)
	if err != nil {
		return 0, nil, errorx.Wrap(err, "keep what a task says", errorx.KindInternal)
	}
	page, err := k.writing(ctx)
	if err != nil {
		return 0, nil, err
	}
	held, err := page.Seal(k.place(column, row), raw)
	if err != nil {
		return 0, nil, err
	}
	return page.Version(), held, nil
}

// openRaw opens held, sealed under version of the space key.
func (k taskKey) openRaw(ctx context.Context, column string, row uuid.UUID, version int32, held []byte) ([]byte, error) {
	page, err := k.keys.Version(ctx, k.owner, version, k.task.String())
	if err != nil {
		return nil, err
	}
	return page.Open(k.place(column, row), held)
}

// open reads into said what seal kept. A value that does not open leaves
// said empty, so that it keeps no other back (ADR-0467 decision 5).
func (k taskKey) open(ctx context.Context, column string, row uuid.UUID, version int32, held []byte, said any) error {
	raw, err := k.openRaw(ctx, column, row, version, held)
	if errors.Is(err, seal.ErrSealed) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, said); err != nil {
		return errorx.Wrap(err, "read what is kept of a task", errorx.KindInternal)
	}
	return nil
}
