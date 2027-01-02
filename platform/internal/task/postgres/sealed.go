package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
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
		For   string `json:"for,omitempty"`
	}
	questionSaid struct {
		Text     string       `json:"text"`
		Context  string       `json:"context,omitempty"`
		Multiple bool         `json:"multiple,omitempty"`
		Buttons  []buttonSaid `json:"buttons,omitempty"`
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
		For   string `json:"for,omitempty"`
	}
	answerSaid struct {
		Button *int   `json:"button,omitempty"`
		Picks  []int  `json:"picks,omitempty"`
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

// pageAfter is the token of the comments after the one at seq, sealed
// under version of the space key. A comment's place is counted over
// every organization's, so the token says it to nobody.
func (k taskKey) pageAfter(ctx context.Context, version int32, seq int64) (string, error) {
	// Of one width, so that its length does not tell it either.
	return k.sealToken(ctx, task.ColumnCommentPage, version, fmt.Appendf(nil, "%019d", seq))
}

// placeOf reads the place a token of pageAfter names in this task.
func (k taskKey) placeOf(ctx context.Context, token string) (int64, error) {
	raw, err := k.openToken(ctx, task.ColumnCommentPage, token)
	if err != nil {
		return 0, err
	}
	seq, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return 0, listfilter.ErrToken
	}
	return seq, nil
}

// sealToken is the token of a page that ends at held, sealed as column
// under version of the space key.
func (k taskKey) sealToken(ctx context.Context, column string, version int32, held []byte) (string, error) {
	page, err := k.keys.Version(ctx, k.owner, version, k.task.String())
	if err != nil {
		return "", err
	}
	sealed, err := page.Seal(k.place(column, k.task), held)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(int64(version), 10) + "." + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// openToken answers what sealToken sealed.
func (k taskKey) openToken(ctx context.Context, column, token string) ([]byte, error) {
	of, sealed, _ := strings.Cut(token, ".")
	version, err := strconv.ParseInt(of, 10, 32)
	if err != nil || version < 1 {
		return nil, listfilter.ErrToken
	}
	held, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		return nil, listfilter.ErrToken
	}
	raw, err := k.openRaw(ctx, column, k.task, int32(version), held)
	// A version the space has no key of is of no page.
	if errorx.IsKind(err, errorx.KindDataLoss) {
		return nil, listfilter.ErrToken
	}
	return raw, err
}
