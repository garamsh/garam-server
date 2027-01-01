package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

// orgSeats is what a lockedOrg has of seats, registered bots and skills.
type orgSeats struct {
	seats         *seatpg.Store
	registrations *registrationpg.Store
	skills        *documentpg.Store

	// open has no bot, and right, a place in the project, on its list.
	open  grn.GRN
	right string
	// asked is a request to the owner, who confirmed right with it, and
	// applied an application of the member's.
	asked, applied string
	// filled is the seat of the owner's bot seated.
	filled, seated grn.GRN
	// offered is a registration the member asked for.
	offered grn.GRN
	// given is a skill the bots are given, written one they are not, and
	// pageless one whose page was deleted.
	given, written, pageless string
}

func (w *lockedOrg) addSeats(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	w.seats, w.registrations = seatpg.New(w.pool, keySpace(t, w.pool)), registrationpg.New(w.pool, keySpace(t, w.pool))
	w.skills = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	seatOf := func() (grn.GRN, string) {
		s, err := w.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seatTerms, InstructionsShown: true})
		require.NoError(t, err)
		right, err := w.seats.AddRight(ctx, w.org, s.GRN, seat.Right{Kind: seat.RightProject, Resource: w.project.String()})
		require.NoError(t, err)
		return s.GRN, right.ID
	}
	ask := func(of grn.GRN, right string) string {
		s, err := w.seats.Ask(ctx, w.org, of, w.owner, w.owner, 1, []string{right})
		require.NoError(t, err)
		return s.Request.ID
	}
	w.open, w.right = seatOf()
	w.asked = ask(seatOf())
	filled, right := seatOf()
	m, err := w.seats.Accept(ctx, w.org, w.owner, ask(filled, right), acceptance(1, laptop))
	require.NoError(t, err)
	w.filled, w.seated = filled, m.Bot
	application, err := w.seats.ApplyNew(ctx, w.org, w.member, seatTerms)
	require.NoError(t, err)
	w.applied = application.Request.ID
	offered, err := w.registrations.Request(ctx, w.org, w.member, botOffer)
	require.NoError(t, err)
	w.offered = offered.GRN

	page := func(applied bool) string {
		made, err := w.skills.CreateSkill(ctx, w.org, w.owner.String(), "Refunds")
		require.NoError(t, err)
		_, err = w.skills.ChangeNode(ctx, w.org, w.owner.String(), made.ID, document.NodeChange{Body: text("Ask first.\n"), Version: 1})
		require.NoError(t, err)
		if applied {
			require.NoError(t, w.skills.ApplySkill(ctx, w.org, w.firstUse(made.ID)))
		}
		return made.ID
	}
	w.given, w.written, w.pageless = page(true), page(false), page(true)
	execSQL(t, w.pool, `DELETE FROM cowork_nodes WHERE id = $1::uuid`, w.pageless)
}

// botOffer is a bot a member asks to register.
var botOffer = registration.Offer{Name: "Helper", Soul: "Helps.", Isolation: registration.IsolationIsolated}

// firstUse gives every bot the skill id as addSeats wrote it.
func (w *lockedOrg) firstUse(id string) skill.Application {
	return skill.Application{ID: id, By: w.owner.String(), PageVersion: 2, Target: &skill.TargetChange{All: true}}
}

// seatChanges are the changes of TestOrgStore_ChangesOfOneOrganizationLineUp
// that are of a seat, a registered bot or a skill.
var seatChanges = map[string]func(ctx context.Context, w lockedOrg) error{
	"a seat made": func(ctx context.Context, w lockedOrg) error {
		return err2(w.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seatTerms}))
	},
	"a seat's keeper": func(ctx context.Context, w lockedOrg) error {
		return err2(w.seats.Change(ctx, w.org, w.open, w.owner, seat.Patch{Keeper: &w.member}))
	},
	"a seat's terms": func(ctx context.Context, w lockedOrg) error {
		return err2(w.seats.ChangeTerms(ctx, w.org, w.open, w.owner, 1, seatTerms))
	},
	"a seat deleted": func(ctx context.Context, w lockedOrg) error {
		return w.seats.Delete(ctx, w.org, w.filled, w.owner, 1, w.seated)
	},
	"a bot out of its seat": func(ctx context.Context, w lockedOrg) error {
		return w.seats.Remove(ctx, w.org, w.filled, w.owner, w.seated)
	},
	"an entry on a seat's list": func(ctx context.Context, w lockedOrg) error {
		return err2(w.seats.AddRight(ctx, w.org, w.open, seat.Right{Kind: seat.RightTeam, Resource: w.team.String()}))
	},
	"an entry off a seat's list": func(ctx context.Context, w lockedOrg) error {
		return w.seats.RemoveRight(ctx, w.org, w.open, w.right)
	},
	"a member asked for a bot": func(ctx context.Context, w lockedOrg) error {
		return err2(w.seats.Ask(ctx, w.org, w.open, w.owner, w.member, 1, nil))
	},
	"a request taken back": func(ctx context.Context, w lockedOrg) error {
		return w.seats.TakeBack(ctx, w.org, w.owner, w.asked, 1)
	},
	"a request accepted": func(ctx context.Context, w lockedOrg) error {
		return err2(w.seats.Accept(ctx, w.org, w.owner, w.asked, acceptance(1, laptop)))
	},
	"an application approved": func(ctx context.Context, w lockedOrg) error {
		return err2(w.seats.Approve(ctx, w.org, w.owner, w.applied, 1, nil))
	},
	"an application declined": func(ctx context.Context, w lockedOrg) error {
		return w.seats.DeclineApplication(ctx, w.org, w.owner, w.applied, 1)
	},
	"a registration asked for": func(ctx context.Context, w lockedOrg) error {
		return err2(w.registrations.Request(ctx, w.org, w.member, botOffer))
	},
	"a registration approved": func(ctx context.Context, w lockedOrg) error {
		return err2(w.registrations.Approve(ctx, w.offered, 1))
	},
	"a registration ended": func(ctx context.Context, w lockedOrg) error {
		return w.registrations.End(ctx, w.offered)
	},
	"a skill applied": func(ctx context.Context, w lockedOrg) error {
		return w.skills.ApplySkill(ctx, w.org, w.firstUse(w.written))
	},
	"a skill switched off": func(ctx context.Context, w lockedOrg) error {
		off := false
		return w.skills.ChangeSkill(ctx, w.org, skill.Change{ID: w.given, By: w.owner.String(), On: &off})
	},
	"a skill deleted": func(ctx context.Context, w lockedOrg) error {
		return w.skills.DeleteSkill(ctx, w.org, w.pageless)
	},
	"a public skill added": func(ctx context.Context, w lockedOrg) error {
		p := publicEntry("refunds", publicBody)
		return err2(w.skills.AddPublicSkill(ctx, w.org, skill.Addition{
			By: w.owner.String(), Name: p.Name.En, Summary: p.Summary.En, Body: p.Body, Target: skill.TargetChange{All: true},
			Source: skill.Source{Skill: p.ID, Version: p.Version, SHA256: p.SHA256},
		}))
	},
}

// A step on a seat waits for whom it names beside who takes it, and for
// nobody else.
func TestOrgFence_AStepOnASeatRestsOnWhomItNames(t *testing.T) {
	type step struct {
		method, path, body string
		of                 grn.GRN
	}
	for name, take := range map[string]func(w *fencedOrg) step{
		"who confirmed what a bot is given": func(w *fencedOrg) step {
			s, err := w.seats.Ask(context.Background(), w.org, w.open, w.admin, w.owner, 1, []string{w.right})
			require.NoError(t, err)
			return step{http.MethodPost, "/seat-requests/" + s.Request.ID + "/acceptance",
				`{"version":1,"isolation":"isolated","pc":{"id":"pc-laptop","name":"Laptop"}}`, w.admin}
		},
		"who is to keep it": func(w *fencedOrg) step {
			return step{http.MethodPatch, "/seats/" + w.open.Identifier, `{"keeper":"` + w.admin.String() + `"}`, w.admin}
		},
		"a team it is to be in": func(w *fencedOrg) step {
			return step{http.MethodPatch, "/seats/" + w.open.Identifier, `{"teams":["` + w.team.String() + `"]}`, w.team}
		},
		"who is asked for a bot": func(w *fencedOrg) step {
			return step{http.MethodPost, "/seat-requests", `{"seat":"` + w.open.String() + `","version":1,"member":"` + w.apart.String() + `","rights":[]}`, w.apart}
		},
		"the project of what is confirmed": func(w *fencedOrg) step {
			return step{http.MethodPost, "/seat-requests",
				`{"seat":"` + w.open.String() + `","version":1,"member":"` + w.apart.String() + `","rights":["` + w.right + `"]}`, w.project}
		},
		"who offered a bot": func(w *fencedOrg) step {
			return step{http.MethodPost, "/registered-bots/" + w.offered.Identifier + "/approval", `{"soulVersion":1}`, w.member}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			s := take(w)
			w.carry(t)
			change := func(g grn.GRN) {
				execSQL(t, w.pool, `SELECT policy_outbox_mark('Iam::User', $1, $2)`, g.String(), w.org.String())
			}
			change(s.of)
			status, body := browse(t, s.method, w.url+"/v1/orgs/acme"+s.path, w.ownerCookie, s.body)
			assert.Equal(t, http.StatusConflict, status, body)
			assert.Contains(t, body, `"org.busy"`)

			w.carry(t)
			change(w.newcomer)
			status, body = browse(t, s.method, w.url+"/v1/orgs/acme"+s.path, w.ownerCookie, s.body)
			assert.Less(t, status, 300, body)
		})
	}
}
