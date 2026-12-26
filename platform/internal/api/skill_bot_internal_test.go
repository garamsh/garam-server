package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// waitingSkillsFailing offers two skills that wait, the text of the
// second failing with err.
type waitingSkillsFailing struct {
	skill.Store
	err error
}

func (w waitingSkillsFailing) Offers(context.Context, grn.GRN, grn.GRN) ([]skill.Offer, error) {
	return []skill.Offer{{ID: "a", InUse: 1, Seated: true}, {ID: "b", InUse: 1, Seated: true}}, nil
}

func (w waitingSkillsFailing) SkillVersion(_ context.Context, _ grn.GRN, id string, _ int) (skill.Version, error) {
	if id == "b" {
		return skill.Version{}, w.err
	}
	return skill.Version{Number: 1}, nil
}

// The count of skills waiting is that of the list of them: a version
// that does not open is in neither.
func TestSkillsWaiting_AVersionThatDoesNotOpenIsNotCounted(t *testing.T) {
	for kind, want := range map[errorx.Kind]int{
		errorx.KindDataLoss:    1,
		errorx.KindNotFound:    1,
		errorx.KindUnavailable: 2,
	} {
		s := new(Server).WithSkills(waitingSkillsFailing{err: errorx.New(kind, "lost")})

		n, err := s.skillsWaiting(context.Background(), grn.GRN{}, grn.GRN{})

		require.NoError(t, err)
		assert.Equal(t, want, n, kind)
	}
}
