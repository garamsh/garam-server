package orgfence_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// steps is what happened, in its order.
type steps struct{ said []string }

func (s *steps) Begin(_ context.Context, org grn.GRN) (func(), error) {
	s.said = append(s.said, "begin "+org.Identifier)
	return func() { s.said = append(s.said, "done") }, nil
}

type written struct {
	policyrelay.Service
	*steps
	answer error
}

var errRefused = errorx.New(errorx.KindPermissionDenied, "refused")

func (w written) wrote() error {
	w.said = append(w.said, "write")
	if w.answer != nil {
		return w.answer
	}
	return errRefused
}

func (w written) Create(context.Context, policyrelay.Write, string, policyrelay.Body) error {
	return w.wrote()
}
func (w written) AppendVersion(context.Context, policyrelay.Write, policyrelay.Body) (int32, error) {
	return 7, w.wrote()
}
func (w written) Activate(context.Context, policyrelay.Write) error        { return w.wrote() }
func (w written) RollBack(context.Context, policyrelay.Write, int32) error { return w.wrote() }
func (w written) Delete(context.Context, policyrelay.Write) error          { return w.wrote() }
func (w written) Rename(context.Context, policyrelay.Write, string) error  { return w.wrote() }
func (w written) Deactivate(context.Context, policyrelay.Write) error      { return w.wrote() }
func (w written) Purge(context.Context, policyrelay.Purge) ([]string, error) {
	return []string{"p"}, w.wrote()
}

// reads are the operations of the relay that write nothing. One that is
// added is in it, or is counted.
var reads = map[string]bool{"PersonWrote": true, "Check": true, "Try": true, "Test": true, "Get": true, "List": true,
	"ListWithBodies": true, "WroteAny": true, "Naming": true, "ListAudit": true}

func TestCounted_BeginsBeforeEveryWriteAndEndsAfterIt(t *testing.T) {
	acme := grn.Org("acme")
	relay := reflect.TypeFor[policyrelay.Service]()
	for i := range relay.NumMethod() {
		m := relay.Method(i)
		if reads[m.Name] {
			continue
		}
		t.Run(m.Name, func(t *testing.T) {
			var s steps
			call := reflect.ValueOf(orgfence.Counted(written{steps: &s}, &s)).MethodByName(m.Name)
			args := []reflect.Value{reflect.ValueOf(context.Background())}
			for j := 1; j < m.Type.NumIn(); j++ {
				arg := reflect.New(m.Type.In(j)).Elem()
				if arg.Kind() == reflect.Struct && arg.FieldByName("Org").IsValid() {
					arg.FieldByName("Org").Set(reflect.ValueOf(acme))
				}
				args = append(args, arg)
			}
			out := call.Call(args)
			assert.Equal(t, []string{"begin acme", "write", "done"}, s.said)
			assert.Equal(t, errRefused, out[len(out)-1].Interface())
			if len(out) == 2 {
				assert.False(t, out[0].IsZero(), "the answer is lost")
			}
		})
	}
}

// What was not answered may be written after, so it is waited for until it
// lapses.
func TestCounted_EndsOnlyWhereTheServiceAnswered(t *testing.T) {
	for kind, ends := range map[errorx.Kind]bool{
		errorx.KindInvalidArgument: true, errorx.KindNotFound: true, errorx.KindAlreadyExists: true,
		errorx.KindFailedPrecondition: true, errorx.KindPermissionDenied: true, errorx.KindUnauthenticated: true,
		errorx.KindUnimplemented: true,
		errorx.KindCanceled:      false, errorx.KindDeadlineExceeded: false, errorx.KindUnavailable: false,
		errorx.KindInternal: false, errorx.KindUnknown: false, errorx.KindAborted: false, errorx.KindDataLoss: false,
	} {
		t.Run(kind.String(), func(t *testing.T) {
			var s steps
			relay := orgfence.Counted(written{steps: &s, answer: errorx.New(kind, "x")}, &s)
			require.Error(t, relay.Delete(context.Background(), policyrelay.Write{Org: grn.Org("acme")}))
			want := []string{"begin acme", "write"}
			if ends {
				want = append(want, "done")
			}
			assert.Equal(t, want, s.said)
		})
	}
}

func TestChange_IsNotWrittenWhereNothingWasNoted(t *testing.T) {
	f := orgfence.New(nil, 0)
	acme := grn.Org("acme")
	err := f.Run(context.Background(), acme, false, func(ctx context.Context, c *orgfence.Change) {
		require.Error(t, c.Hold(acme, func(bool) (orgfence.Look, error) { return orgfence.Look{}, nil }))
		assert.False(t, c.Moved())
	})
	require.NoError(t, err)
	require.Error(t, f.Ask(context.Background(), []grn.GRN{acme}), "a request that is not run by the fence")
}
