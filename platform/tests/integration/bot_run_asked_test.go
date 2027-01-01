package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestBotRun_WhoAskedIsReadAsThePolicyServiceIsAskedAboutThem holds whom
// each who asked in a run is asked as, against the schema: a person who is
// active, a bot with its owner, a bot nobody owns, and nobody for one who
// is none of these or is switched off.
func TestBotRun_WhoAskedIsReadAsThePolicyServiceIsAskedAboutThem(t *testing.T) {
	mail := newMailWorld(t, "runasked")
	w := botRunWorld{registrationWorld: mail.registrationWorld, t: t, bot: mail.registered}
	w.runs = botrunpg.New(w.pool)
	w.session = w.signIn("runasked")
	run := w.begin(w.beginning())

	personal := grn.New(grn.RootOwner, "bot", "runasked-mine")
	stranger, gone := grnOf("user", "runasked-stranger"), grn.New(w.org.Identifier, "bot", "runasked-gone")
	execSQL(t, w.pool, `INSERT INTO personal_bots (grn, owner_grn, name) VALUES ($1, $2, 'Mine')`,
		personal.String(), w.sender.String())
	all := []grn.GRN{w.owner, w.sender, stranger, personal, mail.registered, mail.declared, mail.foreign, gone}
	for _, who := range all[1:] {
		execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, run.ID, who.String())
	}
	asked := func() map[string]botrun.Asker {
		t.Helper()
		got, err := w.runs.Asked(context.Background(), run.ID, w.org, w.bot)
		require.NoError(t, err)
		out := map[string]botrun.Asker{}
		for _, a := range got {
			out[a.Who] = a
		}
		require.Len(t, out, len(got), "each is named once")
		return out
	}
	person := func(who grn.GRN) botrun.Asker { return botrun.Asker{Who: who.String(), Subject: who.String()} }
	nobody := func(who grn.GRN) botrun.Asker { return botrun.Asker{Who: who.String()} }
	owner := person(w.owner)
	owner.Owns = true
	want := map[string]botrun.Asker{
		w.owner.String():         owner,
		w.sender.String():        person(w.sender),
		stranger.String():        nobody(stranger),
		personal.String():        {Who: personal.String(), Subject: w.sender.String()},
		mail.registered.String(): {Who: mail.registered.String(), Subject: w.owner.String(), Actor: mail.registered.String()},
		mail.declared.String():   person(mail.declared),
		mail.foreign.String():    nobody(mail.foreign),
		gone.String():            nobody(gone),
	}
	assert.Equal(t, want, asked())

	// A switched off bot is nobody, and so is the bot of a person or the
	// person who is suspended.
	execSQL(t, w.pool, `INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2)`,
		mail.declared.String(), w.org.String())
	execSQL(t, w.pool, `UPDATE personal_bots SET switched_off_at = now() WHERE grn = $1`, personal.String())
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.sender.String())
	want[mail.declared.String()] = nobody(mail.declared)
	want[personal.String()] = nobody(personal)
	want[w.sender.String()] = nobody(w.sender)
	assert.Equal(t, want, asked())

	// A bot whose registration ended is nobody.
	execSQL(t, w.pool, `UPDATE registered_bots SET state = 'ended', ended_at = now() WHERE grn = $1`,
		mail.registered.String())
	assert.Empty(t, asked()[mail.registered.String()].Subject)
	execSQL(t, w.pool, `UPDATE registered_bots SET state = 'active', ended_at = NULL WHERE grn = $1`,
		mail.registered.String())

	// A bot whose owner is suspended is asked about for nobody.
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owner.String())
	got := asked()[mail.registered.String()]
	assert.Empty(t, got.Subject)
}
