package orgfence_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// steps is what happened, in its order. needs is the change each writer's
// write rests on, and named what the writes named.
type steps struct {
	said  []string
	needs map[grn.GRN]int64
	named []int64
	began []grn.GRN
}

func (s *steps) Begin(_ context.Context, org grn.GRN, who ...grn.GRN) (needs int64, done func(), err error) {
	s.said = append(s.said, "begin "+org.Identifier)
	s.began = append(s.began, who...)
	for _, w := range who {
		needs = max(needs, s.needs[w])
	}
	return needs, func() { s.said = append(s.said, "done") }, nil
}

type written struct {
	policyrelay.Service
	*steps
	answer error
}

var errRefused = errorx.New(errorx.KindPermissionDenied, "refused")

func (w written) wrote(of ...policyrelay.Write) error {
	for _, o := range of {
		w.named = append(w.named, o.NeedsCarried)
	}
	w.said = append(w.said, "write")
	if w.answer != nil {
		return w.answer
	}
	return errRefused
}

func (w written) Create(_ context.Context, of policyrelay.Write, _ string, _ policyrelay.Body) error {
	return w.wrote(of)
}
func (w written) AppendVersion(_ context.Context, of policyrelay.Write, _ policyrelay.Body) (int32, error) {
	return 7, w.wrote(of)
}
func (w written) Activate(_ context.Context, of policyrelay.Write) error          { return w.wrote(of) }
func (w written) RollBack(_ context.Context, of policyrelay.Write, _ int32) error { return w.wrote(of) }
func (w written) Delete(_ context.Context, of policyrelay.Write) error            { return w.wrote(of) }
func (w written) Rename(_ context.Context, of policyrelay.Write, _ string) error  { return w.wrote(of) }
func (w written) Deactivate(_ context.Context, of policyrelay.Write) error        { return w.wrote(of) }
func (w written) Undo(_ context.Context, of policyrelay.Write, _ int64) (policyrelay.Undone, error) {
	return policyrelay.Undone{By: "a rule's writer"}, w.wrote(of)
}
func (w written) Purge(context.Context, policyrelay.Purge) ([]string, error) {
	return []string{"p"}, w.wrote()
}

// reads are the operations of the relay that write nothing. One that is
// added is in it, or is counted. CheckMembership stores nothing, and the
// route that asks it waited for its caller's changes before (manager).
var reads = map[string]bool{"PersonWrote": true, "Check": true, "Try": true, "Test": true, "Get": true, "List": true,
	"CheckMembership": true,
	"ListWithBodies":  true, "WroteAny": true, "Naming": true, "ListAudit": true}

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

// A write that is decided on its writer's rights names the last change of
// them that is on its way, and one the policy service is behind on is to be
// asked for again. So is a purge that may judge a guardrail.
func TestCounted_NamesTheChangeOfItsWriterAndIsBusyWhereTheServiceIsBehind(t *testing.T) {
	acme, ada := grn.Org("acme"), grn.New("acme", "user", "ada")
	s := &steps{needs: map[grn.GRN]int64{ada: 7}}
	relay := orgfence.Counted(written{steps: s, answer: errorx.Wrap(policyrelay.ErrBehind, "x")}, s)
	ctx, by := context.Background(), policyrelay.Write{Writer: ada, Org: acme}

	_, appended := relay.AppendVersion(ctx, by, policyrelay.Body{})
	for name, err := range map[string]error{
		"create": relay.Create(ctx, by, "n", policyrelay.Body{}), "append": appended,
		"activate": relay.Activate(ctx, by), "roll back": relay.RollBack(ctx, by, 1), "delete": relay.Delete(ctx, by),
		"rename": relay.Rename(ctx, by, "n"), "deactivate": relay.Deactivate(ctx, by),
	} {
		assert.Equal(t, orgfence.ErrBusy, err, name)
	}
	assert.Equal(t, []int64{7, 7, 7, 7, 7, 7, 7}, s.named)
	assert.Equal(t, 7, len(s.said)/3, "each was answered, so none is waited for")

	s.said = nil
	_, err := relay.Purge(ctx, policyrelay.Purge{Actor: ada, Org: acme})
	assert.Equal(t, orgfence.ErrBusy, err)
	assert.Equal(t, []string{"begin acme", "write", "done"}, s.said)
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

// A purge that judges a guardrail names its actor's last change, and one
// that keeps them all names none.
func TestCounted_APurgeThatJudgesAGuardrailNamesItsActorsChange(t *testing.T) {
	ada := grn.New("acme", "user", "ada")
	for _, keeps := range []bool{false, true} {
		s := &steps{needs: map[grn.GRN]int64{ada: 5}}
		var asked policyrelay.Purge
		relay := orgfence.Counted(purged{asked: &asked}, s)

		_, err := relay.Purge(context.Background(), policyrelay.Purge{Actor: ada, Org: grn.Org("acme"), KeepsNaming: keeps})

		require.NoError(t, err)
		want := int64(5)
		if keeps {
			want = 0
		}
		assert.Equal(t, want, asked.NeedsCarried, "keeps naming: %v", keeps)
	}
}

// purged records the purge it was asked.
type purged struct {
	policyrelay.Service
	asked *policyrelay.Purge
}

func (p purged) Purge(_ context.Context, asked policyrelay.Purge) ([]string, error) {
	*p.asked = asked
	return nil, nil
}

type oneAsker struct{ who grn.GRN }

func (o oneAsker) Asked(context.Context, string, grn.GRN, grn.GRN) ([]botrun.Asker, error) {
	return []botrun.Asker{{Who: o.who.String(), Subject: o.who.String()}}, nil
}

// A write and a purge made in a bot's run count the changes of who asked
// in it as they count the writer's.
func TestCounted_NamesWhoAskedInTheRun(t *testing.T) {
	acme, asker := grn.Org("acme"), grn.New(grn.RootOwner, "user", "bob")
	theBot := grn.New("acme", "bot", "parcels")
	ctx := asking.With(context.Background())
	require.NoError(t, asking.Resolver{Runs: oneAsker{asker}}.
		Enter(ctx, theBot, botrun.Standing{ID: "r", Kind: botrun.KindGiven}))
	s := &steps{needs: map[grn.GRN]int64{asker: 9}}
	relay := orgfence.Counted(written{steps: s}, s)

	_ = relay.Activate(ctx, policyrelay.Write{Org: acme, Writer: theBot})
	_, err := relay.Purge(ctx, policyrelay.Purge{Org: acme, Actor: theBot})
	require.ErrorIs(t, err, errRefused)

	assert.Equal(t, []grn.GRN{asker, theBot, asker, theBot}, s.began)
}
