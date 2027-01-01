package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	messagepg "github.com/garamsh/garam-server/platform/internal/message/postgres"
	"github.com/garamsh/garam-server/platform/internal/message/transit"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	orgeventpg "github.com/garamsh/garam-server/platform/internal/orgevent/postgres"
	"github.com/garamsh/garam-server/platform/internal/product"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	skillpkg "github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// secret is in everything the sealed world writes, so one search of the
// stored bytes finds any of it left in plaintext.
const secret = "zqsecretqz"

// sealedTables are the tables whose texts are sealed under a space key:
// the Cowork's, and those of what people and bots write to one another.
var sealedTables = []string{
	"cowork_nodes", "cowork_node_versions", "cowork_files", "cowork_live_states", "cowork_live_updates",
	"cowork_live_checkpoints", "cowork_changes", "cowork_comments", "cowork_room_messages", "cowork_runs", "cowork_wakes", "cowork_copies",
	"cowork_task_moves", "cowork_questions", "cowork_answers", "cowork_errand_questions", "cowork_errand_answers", "cowork_blobs",
	"org_skill_versions", "cowork_draft_keys",
	"org_messages", "org_chat_settings", "messages", "registered_bot_mail", "bot_seat_mail",
	"team_mail", "org_mail",
	"tasks", "task_moves", "task_questions", "task_answers", "task_comments",
	"registered_bots", "bot_seat_terms", "bot_declarations", "bot_declaration_changes", "store_orders", "store_order_messages", "product_items",
	"task_errand_questions", "task_errand_answers",
}

// plainTables are those of sealedTables whose rows an unsealing writes
// back: a file in the store, a skill's version, a draft key and what a
// task keeps are never in plaintext.
func plainTables() []string {
	return slices.DeleteFunc(slices.Clone(sealedTables), func(table string) bool {
		return table == "cowork_blobs" || table == "org_skill_versions" || table == "cowork_draft_keys" ||
			slices.Contains(taskTables, table)
	})
}

// sealedWorld is an organization holding a row in every sealed table.
type sealedWorld struct {
	registrationWorld
	t           *testing.T
	store       *documentpg.Store
	page, child string
	task        string
	file, room  string
	// sent is a page whose file is in files, and file one whose file an
	// earlier server kept in the database.
	sent   string
	files  documentpg.Files
	keeper grn.GRN
	// mailed is a bot that holds mail, desk a seat, cluster where a bot is
	// declared, and order one with a message.
	mailed, desk, cluster grn.GRN
	order                 string
	// word begins everything it says.
	word string
}

// saysWords tells bots what they are to do, and says something of an
// order.
func (w *sealedWorld) saysWords() {
	w.t.Helper()
	ctx := context.Background()
	_, err := w.registrationWorld.store.Request(ctx, w.org, w.sender, registration.Offer{
		Name: "Reader", Soul: w.word + " soul", Isolation: registration.IsolationOnThisPC,
	})
	require.NoError(w.t, err)
	declared, err := bot.ParseDeclaredObject([]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"reviewer"},
		"spec":{"persona":{"role":"` + w.word + ` role"},"agent":{"harness":"claude-code"}}}`))
	require.NoError(w.t, err)
	_, _, err = botpg.New(w.pool, w.store).Declare(ctx, w.cluster, w.mailed.Identifier, declared)
	require.NoError(w.t, err)

	shop, maker := productpg.New(w.pool, w.store), w.owner.String()
	p, err := shop.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: maker})
	require.NoError(w.t, err)
	_, err = shop.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Make", Owner: maker})
	require.NoError(w.t, err)
	_, err = shop.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Blue mugs", Summary: "Made to order"})
	require.NoError(w.t, err)
	_, err = shop.Publish(ctx, w.org, p.ID, true)
	require.NoError(w.t, err)
	order, err := shop.Place(ctx, p.ID, w.sender.String(), product.OrderDraft{Title: "A mug", Request: w.word + " asks", For: product.ForMe}, w.sender.String())
	require.NoError(w.t, err)
	w.order = order.ID
	_, err = shop.Say(ctx, order.ID, product.Message{Author: maker, Side: product.Maker, Kind: product.KindMessage, Body: w.word + " blue"})
	require.NoError(w.t, err)
}

// asksOnAnErrand has a personal bot of Bob's ask him something on the
// task page and be answered.
func (w sealedWorld) asksOnAnErrand(page string) {
	w.t.Helper()
	ctx := context.Background()
	bob := w.sender.String()
	// An errand's row outlives the organization of a run before.
	execSQL(w.t, w.pool, `DELETE FROM cowork_errands WHERE owner_grn = $1`, bob)
	scout, _, err := botrecord.DeclarePersonal(ctx, botrecordpg.New(w.pool), w.sender, botrecord.Declaration{Name: "Scout", PC: errandDesk})
	require.NoError(w.t, err)
	run := runWorld{errandWorld: errandWorld{taskWorld: taskWorld{t: w.t, liveWorld: liveWorld{w: w.registrationWorld, store: w.store}, bob: bob}}}
	session := run.session()
	run.laptop = session
	require.NoError(w.t, run.assign(page, run.draft(page, scout.GRN)))
	_, err = run.take(*run.task(page).Errand, session, runKey("a"))
	require.NoError(w.t, err)
	word := run.word(*run.task(page).Errand, 1, session, runKey("a"))
	require.NoError(w.t, run.asks(word, page, document.ErrandQuestion{Kind: document.ErrandAsksQuestion, Asks: cowork.Question{Text: w.word + " asked"}}))
	require.NoError(w.t, run.answer(page, document.ErrandAnswer{Words: w.word + " answered"}))
}

func newSealedWorld(t *testing.T, name string) sealedWorld {
	return sealedWorldSaying(t, pool(t), name, secret)
}

// sealedWorldSaying is newSealedWorld beside what p holds already, whose
// every word begins with secret.
func sealedWorldSaying(t *testing.T, p *pgxpool.Pool, name, secret string) sealedWorld {
	t.Helper()
	ctx := context.Background()
	w := sealedWorld{registrationWorld: registrationWorldIn(t, p, name), t: t, word: secret}
	engine := yjsEngine(t)
	w.files = filesIn(memory.New())
	w.store = documentpg.New(w.pool, engine, spaceKeys(t)).WithFiles(w.files)
	w.keeper = registration.NewBotGRN(w.org, "keeper")
	keepTask(t, w.registrationWorld)
	ada, bob := w.owner.String(), w.sender.String()
	loa := grnOf("bot", name+"-loa").String()

	other, err := w.store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: secret + " target"})
	require.NoError(t, err)
	page, err := w.store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Title: secret + " page", Body: text(secret + " body [x](node:" + other.ID + ")\n"),
	})
	require.NoError(t, err)
	w.page = page.ID
	_, err = w.store.DraftKey(ctx, w.org, w.owner)
	require.NoError(t, err)
	sheet := cowork.NewSheet()
	sheet.Properties = []cowork.Definition{{ID: "area", Name: secret + " area", Kind: cowork.KindText}}
	_, err = w.store.ChangeSheet(ctx, w.org, ada, page.ID, sheet, page.Version, nil)
	require.NoError(t, err)
	later := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	child, err := w.store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Parent: page.ID, Title: secret + " child", Properties: document.Properties{
			"area": json.RawMessage(`"` + secret + ` value"`), "assignee": value(t, cowork.Person(loa)),
			"when": whenOf(t, later), "attendees": attendeesOf(t, loa, grnOf("bot", secret).String()),
		},
	})
	require.NoError(t, err)
	w.child = child.ID
	_, err = w.store.RecordRun(ctx, w.org, loa, child.ID, document.Run{At: later, Outcome: document.RunFailed, Note: secret + " note"})
	require.NoError(t, err)
	// With nobody it is assigned to the page is a meeting, which wakes.
	_, err = w.store.SetProperties(ctx, w.org, ada, child.ID, 0, map[string]json.RawMessage{"assignee": json.RawMessage("null")})
	require.NoError(t, err)

	joined, err := w.store.JoinLive(ctx, w.org, page.ID)
	require.NoError(t, err)
	doc, err := engine.Open(joined.Update)
	require.NoError(t, err)
	defer doc.Close()
	update, err := doc.Edit([]document.Op{{Insert: secret + " typed\n"}})
	require.NoError(t, err)
	// The first push, the title and the second push join the sheet's
	// version, which is then kept again by its name. Idle, each fold
	// takes the updates in and the first keeps the state it went on from.
	idle := func() {
		execSQL(t, w.pool, `UPDATE cowork_live_updates SET at = at - interval '1 hour'`)
		_, err := w.store.JoinLive(ctx, w.org, page.ID)
		require.NoError(t, err)
	}
	pushed, err := w.store.PushLive(ctx, w.org, ada, page.ID, update)
	require.NoError(t, err)
	idle()
	title := secret + " renamed"
	_, err = w.store.ChangeNode(ctx, w.org, ada, page.ID, document.NodeChange{Title: &title, Version: pushed.Node.Version})
	require.NoError(t, err)
	update, err = doc.Edit([]document.Op{{Insert: secret + " again\n"}})
	require.NoError(t, err)
	_, err = w.store.PushLive(ctx, w.org, ada, page.ID, update)
	require.NoError(t, err)
	idle()
	_, err = w.store.NameVersion(ctx, w.org, page.ID, "", 2, secret+" name")
	require.NoError(t, err)
	_, err = liveWorld{w: w.registrationWorld, store: w.store}.revert(t, bob, page.ID, document.Revert{Version: 2, Note: secret + " reason"})
	require.NoError(t, err)
	_, err = w.store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Parent: page.ID, Title: secret + " told", Properties: document.Properties{"assignee": value(t, cowork.Person(bob))},
	})
	require.NoError(t, err)

	task, err := w.store.MakeTask(ctx, w.org, ada, document.TaskDraft{
		Page: document.NodeDraft{Title: secret + " task"}, Assignee: bob, RequestedBy: ada, Origin: "chat:" + secret,
		Ask: &cowork.Question{Text: secret + " question", Buttons: []cowork.Button{{Label: secret + " label", Kind: cowork.ButtonPrimary, Note: secret + " line"}}},
	})
	require.NoError(t, err)
	w.task = task.ID
	asked, err := w.store.Questions(ctx, w.org, task.ID)
	require.NoError(t, err)
	_, err = w.store.AnswerQuestion(ctx, w.org, bob, task.ID, asked[0].ID, nil, secret+" words")
	require.NoError(t, err)
	last, err := w.store.Moves(ctx, w.org, task.ID, "", 1)
	require.NoError(t, err)
	require.NoError(t, w.store.MoveTask(ctx, w.org, bob, task.ID, document.TaskStep{Move: cowork.MoveTake, Over: last[0].ID, Note: secret + " move"}))
	w.asksOnAnErrand(task.ID)

	file, err := w.store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: secret + ".txt", Kind: document.NodeFile})
	require.NoError(t, err)
	w.file = file.ID
	execSQL(t, w.pool, `INSERT INTO cowork_files (node_id, media_type, data) VALUES ($1, 'text/plain', $2)`, file.ID, []byte(secret+" bytes"))
	require.NoError(t, w.store.Seal(ctx))
	w.sent = uploadFile(t, w.store, w.org, ada, document.UploadDraft{Name: secret + " sent.txt"}, []byte(secret+" sent bytes")).ID
	_, err = w.store.Comment(ctx, onPage(w.org, page.ID), bob, onWords(secret+" comment", secret+" body"), document.CommentTelling{})
	require.NoError(t, err)
	room, err := w.store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: secret + " room", Kind: document.NodeChatRoom})
	require.NoError(t, err)
	w.room = room.ID
	_, err = w.store.PostRoomMessage(ctx, w.org, room.ID, bob, secret+" message", true)
	require.NoError(t, err)
	_, err = w.store.StartMeeting(ctx, w.org, ada, room.ID, document.MeetingDraft{Page: document.NodeDraft{Title: secret + " meeting"}})
	require.NoError(t, err)
	_, err = w.store.Remember(ctx, w.org, w.keeper, document.NodeDraft{Title: secret + " memory", Body: text(secret)})
	require.NoError(t, err)

	chats := chatpg.New(w.pool, w.store)
	_, err = chats.Post(ctx, w.org, ada, false, chat.Draft{To: loa, Body: secret + " chat"})
	require.NoError(t, err)
	called := secret + " chat name"
	require.NoError(t, chats.SetSettings(ctx, w.org, ada, loa, chat.Settings{Name: &called}))
	told, err := message.New(w.keeper, w.keeper, "key-"+name, secret+" told")
	require.NoError(t, err)
	_, err = messagepg.New(w.pool, w.store).Enqueue(ctx, told, nil)
	require.NoError(t, err)

	seats := seatpg.New(w.pool, w.store)
	desk, err := seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret + " instructs"}})
	require.NoError(t, err)
	_, err = seats.Leave(ctx, w.org, desk.GRN, w.sender, secret+" left")
	require.NoError(t, err)
	w.desk, w.cluster = desk.GRN, instancesOf(t, w.pool, connectorIn(t, w.pool, name), 1)[0]
	w.mailed = bot.BotGRN(w.org.Identifier, "decl-"+name)
	w.saysWords()
	_, err = w.registrationWorld.store.Send(ctx, w.mailed, w.sender, secret+" mail")
	require.NoError(t, err)

	team := grn.New(w.org.Identifier, org.ServiceTypeGroup, name+"-team")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(team, "Team", w.org)))
	teams := teammailpg.New(w.pool, w.store)
	_, err = teams.Send(ctx, w.org, teammail.Draft{Team: team.String(), Writer: teammail.Party{GRN: bob, Owner: bob}, Body: secret + " to a team"},
		func(teammail.Chart) (teammail.Receiver, error) {
			return teammail.Receiver{Received: teammail.ByAdmins}, nil
		})
	require.NoError(t, err)
	_, err = orgeventpg.New(w.pool, w.store).SendMail(ctx, w.org, w.owner, secret+" subject", secret+" to everybody")
	require.NoError(t, err)

	_, err = w.store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: secret + " copy", Body: secret + " diary"})
	require.NoError(t, err)
	_, err = w.store.Comment(ctx, onCopy(ada, "n-1"), ada, onWords(secret+" reply", secret+" diary"), document.CommentTelling{})
	require.NoError(t, err)
	skill, err := w.store.CreateSkill(ctx, w.org, ada, secret+" skill")
	require.NoError(t, err)
	said := secret + " how\n"
	_, err = w.store.ChangeNode(ctx, w.org, ada, skill.ID, document.NodeChange{Body: text(said), Version: 1})
	require.NoError(t, err)
	require.NoError(t, w.store.ApplySkill(ctx, w.org, skillpkg.Application{
		ID: skill.ID, By: ada, PageVersion: 2, Target: &skillpkg.TargetChange{All: true},
	}))
	return w
}

// everything reads all the world's stores answer of it, as one JSON
// text. The sizes are left out: they count what a row keeps, which
// sealing changes.
func (w sealedWorld) everything(store *documentpg.Store) string {
	w.t.Helper()
	ctx := context.Background()
	out := map[string]any{}
	keep := func(name string, v any, err error) {
		require.NoError(w.t, err, name)
		out[name] = v
	}
	plain := func(pages []document.Node, err error) ([]document.Node, error) {
		for i := range pages {
			pages[i].Size = 0
		}
		return pages, err
	}
	pages, err := plain(store.Tree(ctx, w.org, document.Without{}))
	keep("tree", pages, err)
	for _, p := range pages {
		versions, err := store.Versions(ctx, w.org, p.ID, "")
		if p.Reserved != "" {
			continue
		}
		keep("versions "+p.ID, versions, err)
		for _, v := range versions {
			full, err := store.Version(ctx, w.org, p.ID, "", v.Version)
			keep(fmt.Sprintf("version %s %d", p.ID, v.Version), full, err)
		}
	}
	past, err := store.Version(ctx, w.org, w.page, "", 3)
	keep("a version later changes joined", past, err)
	told, err := store.Notices(ctx, document.NoticeQuery{Who: w.sender, Max: 10})
	keep("notices", told, err)
	scanned, err := plain(store.Scan(ctx, w.org, document.Cursor{}, document.ScanBatch))
	keep("scan", scanned, err)
	child, err := store.Node(ctx, w.org, w.child)
	child.Size = 0
	keep("child", child, err)
	store.WithFiles(w.files)
	keep("file", string(fileBytes(w.t, store, w.org, w.file)), nil)
	if w.sent != "" {
		keep("sent", string(fileBytes(w.t, store, w.org, w.sent)), nil)
	}
	live, err := store.JoinLive(ctx, w.org, w.page)
	keep("live", live, err)
	comments, err := store.Comments(ctx, onPage(w.org, w.page), openThreads)
	keep("comments", comments, err)
	messages, err := store.RoomMessages(ctx, w.org, w.room, listfilter.Page{Size: document.RoomMessagesPerPage})
	keep("messages", messages, err)
	room, err := store.Room(ctx, w.org, w.room)
	keep("room", room, err)
	tasks, err := store.Tasks(ctx, w.org, w.sender.String(), []string{w.task})
	for i := range tasks {
		tasks[i].Node.Size = 0
	}
	if err == nil {
		err = store.ReadErrandQuestions(ctx, w.org, tasks)
	}
	keep("tasks", tasks, err)
	moves, err := store.Moves(ctx, w.org, w.task, "", 10)
	keep("moves", moves, err)
	memory, err := plain(store.Memory(ctx, w.org, w.keeper, ""))
	keep("memory", memory, err)
	mine, err := store.Copy(ctx, w.owner.String(), "n-1")
	mine.Size = 0
	keep("copy", mine, err)
	chats, err := chatpg.New(w.pool, store).Conversations(ctx, w.org, w.owner.String(), firstChatPage)
	keep("chats", chats, err)
	left, err := seatpg.New(w.pool, store).Left(ctx, w.org, w.sender, listfilter.Filter{})
	keep("left at a seat", left, err)
	mail, err := registrationpg.New(w.pool, store).Waiting(ctx, w.mailed, listfilter.Filter{})
	keep("mail", mail, err)
	teams := teammailpg.New(w.pool, store)
	pieces, err := teams.Waiting(ctx, w.org, teammail.Selection{Every: true}, listfilter.Filter{})
	keep("a team's mail", pieces, err)
	said, err := teams.Bodies(ctx, w.org, []string{pieces[0].ID})
	keep("what it says", said, err)
	everybody, err := orgeventpg.New(w.pool, store).MailOf(ctx, w.sender, orgevent.From{}, listfilter.Filter{Limit: 10})
	keep("mail to everybody", everybody, err)
	desk, err := seatpg.New(w.pool, store).Get(ctx, w.org, w.desk)
	keep("a seat", desk, err)
	bots, err := registrationpg.New(w.pool, store).ListAll(ctx, w.org)
	keep("registered bots", bots, err)
	handed := botpg.New(w.pool, store)
	declared, err := handed.ListDeclarations(ctx, w.cluster)
	for _, d := range declared {
		keep("declared "+d.ID, d.Object.JSON(), nil)
	}
	keep("declarations", len(declared), err)
	start := "c.0"
	for name, after := range map[string]*string{"everything declared": nil, "every change declared": &start} {
		page, err := handed.DeclarationPage(ctx, w.cluster, after, 100)
		keep(name, page, err)
	}
	shelf, err := contactpg.New(w.pool, store).Entries(ctx, w.org, contact.Selection{Every: true})
	keep("contacts", shelf, err)
	placed, err := productpg.New(w.pool, store).Order(ctx, w.order)
	keep("an order", placed, err)
	ordered, err := productpg.New(w.pool, store).Messages(ctx, w.order)
	keep("an order's messages", ordered, err)
	raw, err := json.Marshal(out)
	require.NoError(w.t, err)
	return string(raw)
}

// found answers the tables of the database whose rows hold needle in
// any column, a bytea column's as its bytes.
func found(t *testing.T, p *pgxpool.Pool, needle string) []string {
	t.Helper()
	return holding(t, p, needle, hex.EncodeToString([]byte(needle)))
}

// holding answers the tables whose rows, written out as text, hold one
// of forms.
func holding(t *testing.T, p *pgxpool.Pool, forms ...string) []string {
	t.Helper()
	ctx := context.Background()
	rows, err := p.Query(ctx, `SELECT relname FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace ORDER BY relname`)
	require.NoError(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	require.Subset(t, tables, sealedTables, "the search covers every sealed table")
	var out []string
	for _, table := range tables {
		name := pgx.Identifier{table}.Sanitize()
		if countRows(t, p, `SELECT count(*) FROM `+name+` t WHERE EXISTS (SELECT 1 FROM unnest($1::text[]) f WHERE strpos(t::text, f) > 0)`,
			forms) > 0 {
			out = append(out, table)
		}
	}
	return out
}

// underVersion counts the rows of table at a key version.
func underVersion(t *testing.T, p *pgxpool.Pool, table string, version int) int {
	t.Helper()
	return countRows(t, p, `SELECT count(*) FROM `+table+` WHERE key_version = $1`, version)
}

// TestCoworkSealing_NoTableHoldsWhatAPageSays reads every table of the
// database as it is stored and finds no title, body, property, link,
// sheet, file, comment, message or Yjs state in plaintext. The same
// search over the same rows written back in plaintext is the control.
func TestCoworkSealing_NoTableHoldsWhatAPageSays(t *testing.T) {
	w := newSealedWorld(t, "sealscan")
	for _, table := range sealedTables {
		require.Positive(t, countRows(t, w.pool, `SELECT count(*) FROM `+table), "the world fills %s", table)
		assert.Zero(t, underVersion(t, w.pool, table, 0), "%s holds a row in plaintext", table)
	}
	assert.Empty(t, found(t, w.pool, secret))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE links <> '{}'`), "a link names a page in plaintext")

	before := w.everything(w.store)
	for _, said := range []string{" typed", " again", " renamed", " name", " reason", " told", " question", " label", " line", " words", " move", " asked", " answered", " chat", " chat name", " left", " mail", " to a team", " subject", " to everybody"} {
		assert.Contains(t, before, secret+said, "the store opens what it sealed")
	}
	require.NoError(t, w.store.Unseal(context.Background()))
	assert.ElementsMatch(t, plainTables(), found(t, w.pool, secret), "the search finds what is in plaintext")
	assert.Positive(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE links <> '{}'`))
	assert.JSONEq(t, before, w.everything(w.store), "a row in plaintext reads as it did sealed")
}

// TestCoworkSealing_AValueMovedElsewhereDoesNotOpen copies sealed
// values and wrapped keys between rows, columns, versions and
// organizations in the database, as someone who can write to it may,
// and no read answers one. Each move is undone, and the read answers
// again.
func TestCoworkSealing_AValueMovedElsewhereDoesNotOpen(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealmove")
	second := grnOf("org", "sealmoveother")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(second, "sealmoveother")))
	theirs, err := w.store.CreateNode(ctx, second, w.owner.String(), document.NodeDraft{Title: "Theirs", Body: text("theirs")})
	require.NoError(t, err)

	readPage := func(id string) func(*documentpg.Store) error {
		return func(s *documentpg.Store) error { _, err := s.Node(ctx, w.org, id); return err }
	}
	readVersion := func(s *documentpg.Store) error { _, err := s.Version(ctx, w.org, w.page, "", 2); return err }
	readLive := func(s *documentpg.Store) error { _, err := s.JoinLive(ctx, w.org, w.page); return err }
	readPast := func(s *documentpg.Store) error { _, err := s.Version(ctx, w.org, w.page, "", 3); return err }
	readList := func(s *documentpg.Store) error { _, err := s.Versions(ctx, w.org, w.page, ""); return err }
	for name, c := range map[string]struct {
		table, set, where string
		args              []any
		read              func(*documentpg.Store) error
	}{
		"another page's title": {"cowork_nodes", `title_sealed = (SELECT title_sealed FROM cowork_nodes WHERE id = $2)`,
			`id = $1`, []any{w.page, w.child}, readPage(w.page)},
		"another column's value": {"cowork_nodes", `title_sealed = body_sealed`, `id = $1`, []any{w.page}, readPage(w.page)},
		"another organization's row": {"cowork_nodes", `title_sealed = (SELECT title_sealed FROM cowork_nodes WHERE id = $2)`,
			`id = $1`, []any{w.page, theirs.ID}, readPage(w.page)},
		"an earlier version's body": {"cowork_node_versions",
			`body_sealed = (SELECT body_sealed FROM cowork_node_versions WHERE node_id = $1 AND version = 1)`,
			`node_id = $1 AND version = 2`, []any{w.page}, readVersion},
		"a version's body on the page": {"cowork_nodes",
			`body_sealed = (SELECT body_sealed FROM cowork_node_versions WHERE node_id = $1 ORDER BY version DESC LIMIT 1)`,
			`id = $1`, []any{w.page}, readPage(w.page)},
		"a Yjs state as an update": {"cowork_live_updates",
			`data_sealed = (SELECT state_sealed FROM cowork_live_states WHERE node_id = $1)`, `node_id = $1 AND revision = 1`, []any{w.page}, readPast},
		"a kept state on the page": {"cowork_live_states",
			`state_sealed = (SELECT state FROM cowork_live_checkpoints WHERE node_id = $1)`, `node_id = $1`, []any{w.page}, readLive},
		"a live state as a kept one": {"cowork_live_checkpoints",
			`state = (SELECT state_sealed FROM cowork_live_states WHERE node_id = $1)`, `node_id = $1`, []any{w.page}, readPast},
		"a version's name on another": {"cowork_node_versions",
			`name = (SELECT name FROM cowork_node_versions WHERE node_id = $1 AND name IS NOT NULL)`,
			`node_id = $1 AND version = 1`, []any{w.page}, readList},
		"a note as what a change took": {"cowork_changes",
			`was = (SELECT note FROM cowork_changes WHERE node_id = $1 AND note IS NOT NULL)`,
			`node_id = $1 AND version = 4`, []any{w.page}, readPast},
		"another change's note": {"cowork_changes",
			`note = (SELECT note FROM cowork_changes WHERE node_id = $1 AND note IS NOT NULL)`,
			`node_id = $1 AND version = 1`, []any{w.page}, readList},
		"a cut value": {"cowork_nodes", `properties_sealed = substr(properties_sealed, 1, 20)`, `id = $1`, []any{w.page}, readPage(w.page)},
		"another organization's key": {"cowork_space_keys", `wrapped = (SELECT wrapped FROM cowork_space_keys WHERE owner_grn = $2)`,
			`owner_grn = $1`, []any{w.org.String(), second.String()}, readPage(w.page)},
	} {
		t.Run(name, func(t *testing.T) {
			// A store of its own holds no key opened before the move.
			fresh := func() *documentpg.Store { return documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)) }
			require.NoError(t, c.read(fresh()), "the row reads before")
			execSQL(t, w.pool, `CREATE TABLE sealing_kept AS SELECT * FROM `+c.table)
			t.Cleanup(func() { execSQL(t, w.pool, `DROP TABLE IF EXISTS sealing_kept`) })
			tag, err := w.pool.Exec(ctx, `UPDATE `+c.table+` SET `+c.set+` WHERE `+c.where, c.args...)
			require.NoError(t, err)
			require.EqualValues(t, 1, tag.RowsAffected(), "one value moved")

			err = c.read(fresh())
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%v", err)
			assert.Equal(t, err != nil, c.read(w.store) != nil, "nor does a store that opened it before")

			column := strings.TrimSpace(strings.SplitN(c.set, "=", 2)[0])
			key := map[string]string{
				"cowork_nodes": "k.id = t.id", "cowork_node_versions": "k.node_id = t.node_id AND k.version = t.version",
				"cowork_live_updates":     "k.node_id = t.node_id AND k.revision = t.revision",
				"cowork_live_checkpoints": "k.node_id = t.node_id AND k.revision = t.revision",
				"cowork_live_states":      "k.node_id = t.node_id",
				"cowork_changes":          "k.id = t.id",
				"cowork_space_keys":       "k.owner_grn = t.owner_grn AND k.version = t.version",
			}[c.table]
			execSQL(t, w.pool, `UPDATE `+c.table+` t SET `+column+` = k.`+column+` FROM sealing_kept k WHERE `+key)
			require.NoError(t, c.read(fresh()), "put back, it reads")
		})
	}
}

// TestCoworkSealing_PlaintextRowsAreSealedOnceByEveryProcessTogether
// starts from rows written before the sealing, stops the first pass on
// the way, and lets several processes go on at once while a person
// writes: every row ends sealed and reads as it did.
func TestCoworkSealing_PlaintextRowsAreSealedOnceByEveryProcessTogether(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealfill")
	// More rows than two batches take, in the state the sealing finds
	// them on its first day: no key yet, which a file in the store has
	// from its start.
	_, err := w.store.TrashNode(ctx, w.org, w.owner.String(), w.sent, nil)
	require.NoError(t, err)
	require.NoError(t, w.store.PurgeNode(ctx, w.org, w.owner.String(), w.sent, true, nil))
	w.sent = ""
	for i := range 230 {
		_, err := say(ctx, w.store, w.org, w.owner.String(), w.page, fmt.Sprintf("%s %d", secret, i))
		require.NoError(t, err)
	}
	before := w.everything(w.store)
	require.NoError(t, w.store.Unseal(ctx))
	// Nor has it a skill's version, which keeps the key it is sealed
	// under.
	execSQL(t, w.pool, `DELETE FROM org_skill_versions`)
	execSQL(t, w.pool, `DELETE FROM cowork_space_keys`)
	left, err := w.store.Unsealed(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 232, left["cowork_comments"], "every comment is in plaintext again, the copy's too")

	stopped, cancel := context.WithCancel(ctx)
	cut := &cutAfter{statement: "UPDATE cowork_comments", left: 150, cancel: cancel}
	cutting := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = cut })
	require.Error(t, documentpg.New(cutting, yjsEngine(t), spaceKeys(t)).Seal(stopped), "the first pass is cut")
	left, err = w.store.Unsealed(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 132, left["cowork_comments"], "it is cut in its second batch, whose rows stay as they were")
	require.Zero(t, left["cowork_nodes"])

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Seal(ctx)
		}()
	}
	written, err := w.store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: secret + " meanwhile"})
	require.NoError(t, err)
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	// A row another process held is the next pass's.
	require.NoError(t, w.store.Seal(ctx))
	left, err = w.store.Unsealed(ctx)
	require.NoError(t, err)
	assert.Zero(t, total(left))
	assert.ElementsMatch(t, wordTables, found(t, w.pool, secret), "all but the words, which no pass seals yet")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, w.org.String()),
		"the processes made one key")

	page, err := w.store.Node(ctx, w.org, written.ID)
	require.NoError(t, err)
	assert.Equal(t, secret+" meanwhile", page.Title)
	_, err = w.store.TrashNode(ctx, w.org, w.owner.String(), written.ID, nil)
	require.NoError(t, err)
	require.NoError(t, w.store.PurgeNode(ctx, w.org, w.owner.String(), written.ID, true, nil))
	assert.JSONEq(t, before, w.everything(documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))), "every row reads as it did")
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes n WHERE size <>
		octet_length(title_sealed) + octet_length(body_sealed) + octet_length(properties_sealed) + octet_length(sheet_sealed)
		+ coalesce((SELECT octet_length(data_sealed) FROM cowork_files f WHERE f.node_id = n.id), 0)`), "a page's size is what it keeps")
}

// cutAfter cancels once a statement was sent as often as left says.
type cutAfter struct {
	statement string
	left      int
	cancel    context.CancelFunc
}

func (c *cutAfter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(q.SQL, c.statement) {
		if c.left--; c.left == 0 {
			c.cancel()
		}
	}
	return ctx
}

func (c *cutAfter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TestCoworkSealing_NoPassSealsWhatIsBeingUnsealed runs a pass from
// another process while the first batch is written back.
func TestCoworkSealing_NoPassSealsWhatIsBeingUnsealed(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealunseal")
	var once sync.Once
	var pass error
	during := beforeStatement{statement: "UPDATE cowork_nodes", do: func() { once.Do(func() { pass = w.store.Seal(ctx) }) }}
	unsealing := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = during })
	require.NoError(t, documentpg.New(unsealing, yjsEngine(t), spaceKeys(t)).Unseal(ctx))
	require.Error(t, pass)
	assert.True(t, errorx.IsKind(pass, errorx.KindFailedPrecondition), "%v", pass)
	require.NoError(t, w.store.Seal(ctx), "the next pass seals again")
	assert.ElementsMatch(t, wordTables, found(t, w.pool, secret), "all but the words, which no pass seals yet")
}

// beforeStatement calls do before each statement that begins so.
type beforeStatement struct {
	statement string
	do        func()
}

func (b beforeStatement) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(q.SQL, b.statement) {
		b.do()
	}
	return ctx
}

func (b beforeStatement) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func total(left map[string]int64) int64 {
	var n int64
	for _, c := range left {
		n += c
	}
	return n
}

// TestCoworkSealing_ARotatedKeySealsEveryRowAgainAndIsThenDeleted
// rotates one organization's key and one person's: new writes take the
// new version at once, the sealing brings the rest, and the old version
// is deleted only once no row was under it for a while.
func TestCoworkSealing_ARotatedKeySealsEveryRowAgainAndIsThenDeleted(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealrotate")
	before := w.everything(w.store)
	keys, err := w.store.SpaceKeys(ctx)
	require.NoError(t, err)
	require.Len(t, keys, 3, "the organization's and both people's")
	for _, k := range keys {
		version, err := w.store.Rotate(ctx, k)
		require.NoError(t, err)
		assert.EqualValues(t, 2, version)
	}
	assert.JSONEq(t, before, w.everything(w.store), "the rows read under the version they name")
	_, err = say(ctx, w.store, w.org, w.owner.String(), w.child, secret)
	require.NoError(t, err)
	assert.Equal(t, 1, underVersion(t, w.pool, "cowork_comments", 2), "a write takes the new version")

	require.NoError(t, w.store.Seal(ctx))
	for _, table := range sealedTables {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table+` WHERE key_version <> 2`), "%s was sealed again", table)
	}
	assert.JSONEq(t, before, w.everything(documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))))
	versions := func() int { return countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys`) }
	assert.Equal(t, 6, versions(), "an old version stays for the reads that began before")
	require.NoError(t, w.store.Seal(ctx))
	assert.Equal(t, 6, versions())

	execSQL(t, w.pool, `UPDATE cowork_space_keys SET emptied_at = emptied_at - interval '11 minutes' WHERE version = 1`)
	// A writer that took the old version before the rotation holds it,
	// and what it writes under it is seen before the version goes.
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM cowork_space_keys WHERE owner_grn = $1 AND version = 1 FOR KEY SHARE`, w.org.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE cowork_runs SET key_version = 1`)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- w.store.Seal(ctx) }()
	require.Eventually(t, func() bool {
		return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%LockEmptiedSpaceKey%'`) > 0
	}, 10*time.Second, 20*time.Millisecond, "the deletion waits for the writer")
	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, <-done)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1 AND version = 1`, w.org.String()),
		"a version a row stands under is not deleted")
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1 AND version = 1`, w.owner.String()),
		"the person's old version, which nothing holds, is")

	// This process looks at the version again in ten minutes, since the
	// row did not open; another looks at once.
	execSQL(t, w.pool, `UPDATE cowork_runs SET key_version = 2`)
	w.store = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	require.NoError(t, w.store.Seal(ctx))
	execSQL(t, w.pool, `UPDATE cowork_space_keys SET emptied_at = emptied_at - interval '11 minutes' WHERE version = 1`)
	require.NoError(t, w.store.Seal(ctx))
	assert.Equal(t, 3, versions(), "one version each is left")
	assert.Equal(t, 1, strings.Count(w.everything(w.store), secret+" note"), "and everything reads")
}

// watchedRoot is a root key that can be out of reach and counts what it
// is asked.
type watchedRoot struct {
	seal.Root
	down  atomic.Bool
	calls atomic.Int32
}

func fileRoot(t testing.TB) seal.Root {
	t.Helper()
	sealer, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{7}, ca.KeySize))
	require.NoError(t, err)
	return seal.NewFileRoot(sealer)
}

func (r *watchedRoot) call() error {
	r.calls.Add(1)
	if r.down.Load() {
		return errorx.New(errorx.KindUnavailable, "the root key is out of reach")
	}
	return nil
}

func (r *watchedRoot) Wrap(ctx context.Context, plaintext []byte) (string, error) {
	if err := r.call(); err != nil {
		return "", err
	}
	return r.Root.Wrap(ctx, plaintext)
}

func (r *watchedRoot) Unwrap(ctx context.Context, wrapped string) ([]byte, error) {
	if err := r.call(); err != nil {
		return nil, err
	}
	return r.Root.Unwrap(ctx, wrapped)
}

// TestCoworkSealing_WithoutItsRootKeyNothingIsWrittenInPlaintext takes
// the root key away: a process that opened the organization's key goes
// on, one that did not answers unavailable and stores nothing, and
// nothing is written in plaintext either way.
func TestCoworkSealing_WithoutItsRootKeyNothingIsWrittenInPlaintext(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealoutage")
	ada := w.owner.String()
	rows := func() int {
		n := 0
		for _, table := range sealedTables {
			n += countRows(t, w.pool, `SELECT count(*) FROM `+table)
		}
		return n
	}

	warm := &watchedRoot{Root: fileRoot(t)}
	open := documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(warm))
	_, err := open.Node(ctx, w.org, w.page)
	require.NoError(t, err)
	warm.down.Store(true)
	_, err = open.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: secret + " in the outage"})
	require.NoError(t, err, "a process that holds the key goes on writing")
	_, err = open.Scan(ctx, w.org, document.Cursor{}, document.ScanBatch)
	require.NoError(t, err, "and reading")

	cold := &watchedRoot{Root: fileRoot(t)}
	cold.down.Store(true)
	closed := documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(cold))
	fresh := grnOf("org", "sealoutagenew")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(fresh, "sealoutagenew")))
	kept := rows()
	for name, call := range map[string]func() error{
		"read a page": func() error { _, err := closed.Node(ctx, w.org, w.page); return err },
		"search":      func() error { _, err := closed.Scan(ctx, w.org, document.Cursor{}, document.ScanBatch); return err },
		"create a page": func() error {
			_, err := closed.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: secret})
			return err
		},
		"comment": func() error { _, err := say(ctx, closed, w.org, ada, w.page, secret); return err },
		"post":    func() error { _, err := closed.PostRoomMessage(ctx, w.org, w.room, ada, secret, true); return err },
		"put a file": func() error {
			_, err := closed.WithFiles(w.files).PutFile(ctx, w.org, ada, w.file, 0, []byte(secret))
			return err
		},
		"copy": func() error {
			_, err := closed.PutCopy(ctx, w.sender.String(), "n-2", document.CopyWrite{Name: secret, Body: secret})
			return err
		},
		"the first page of an organization": func() error {
			_, err := closed.CreateNode(ctx, fresh, ada, document.NodeDraft{Title: secret})
			return err
		},
		"seal the rest": func() error { return closed.Seal(ctx) },
	} {
		err := call()
		require.Error(t, err, name)
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%s: %v", name, err)
		assert.NotContains(t, err.Error(), secret, name)
	}
	assert.EqualValues(t, 1, cold.calls.Load(), "a root key out of reach is not asked again by every call")
	assert.Equal(t, kept, rows(), "nothing was stored")
	left, err := w.store.Unsealed(ctx)
	require.NoError(t, err)
	assert.Zero(t, total(left), "and nothing in plaintext")
	assert.Empty(t, found(t, w.pool, secret))

	cold.down.Store(false)
	require.Eventually(t, func() bool {
		_, err := closed.Node(ctx, w.org, w.page)
		return err == nil
	}, 15*time.Second, 200*time.Millisecond, "it goes on by itself once the root key answers")
}

// TestCoworkSealing_AWakeWaitsForItsKeyAndABrokenOneIsDropped holds
// that a meeting's wake is not lost while the root key is out of reach,
// and that one damaged under a key that opens is let go.
func TestCoworkSealing_AWakeWaitsForItsKeyAndABrokenOneIsDropped(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealwake")
	execSQL(t, w.pool, `UPDATE cowork_wakes SET at = now() - interval '1 second'`)
	require.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM cowork_wakes`), "the two attendees'")
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	due, err := documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(root)).TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	assert.Empty(t, due)
	require.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM cowork_wakes`), "the wakes wait")
	due, err = w.store.TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	require.Len(t, due, 2)
	assert.Contains(t, due[0].Who+due[1].Who, secret)

	_, err = w.store.SetProperties(ctx, w.org, w.owner.String(), w.child, 0, map[string]json.RawMessage{
		"when": whenOf(t, time.Now().Add(2*time.Hour).UTC().Truncate(time.Second)),
	})
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE cowork_wakes SET at = now() - interval '1 second', who_sealed = substr(who_sealed, 2)`)
	require.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM cowork_wakes`))
	due, err = w.store.TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	assert.Empty(t, due)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_wakes`), "one that never opens holds back no other")
}

// TestCoworkSealing_AWakeWhoseKeyDoesNotOpenStaysAndHoldsBackNoOther
// names the wrong root key, as a deployment's settings may, for an
// organization with more due wakes than one call takes. None is lost,
// another organization's are taken past them, the log names the owner
// and the kind of error, and the right key brings them back.
func TestCoworkSealing_AWakeWhoseKeyDoesNotOpenStaysAndHoldsBackNoOther(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealwakekey")
	other := grnOf("org", "sealwakeother")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "sealwakeother")))
	wrong, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{8}, ca.KeySize))
	require.NoError(t, err)
	store := documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(seal.NewFileRoot(wrong)))
	page, err := store.CreateNode(ctx, other, w.owner.String(), document.NodeDraft{
		Title: "Standup", Properties: document.Properties{
			"when":      whenOf(t, time.Now().Add(time.Hour).UTC().Truncate(time.Second)),
			"attendees": attendeesOf(t, grnOf("bot", "one").String(), grnOf("bot", "two").String(), grnOf("bot", "three").String()),
		},
	})
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE cowork_wakes SET at = now() - CASE WHEN node_id = $1 THEN interval '1 second' ELSE interval '1 hour' END`, page.ID)
	held := func() int {
		return countRows(t, w.pool, `SELECT count(*) FROM cowork_wakes WHERE node_id = $1`, w.child)
	}
	require.Equal(t, 2, held(), "due before the others")

	var log lockedBuffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	for range 3 {
		due, err := store.TakeWakes(ctx, 1, everyWake)
		require.NoError(t, err)
		require.Len(t, due, 1, "the ones whose key opens come through")
		assert.Equal(t, page.ID, due[0].Node)
		require.Equal(t, 2, held(), "and those whose key does not stay")
	}
	due, err := store.TakeWakes(ctx, 1, everyWake)
	require.NoError(t, err)
	assert.Empty(t, due)
	require.Equal(t, 2, held())
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	require.Len(t, lines, 4, "one line a call, not one a wake: %s", log.String())
	for _, line := range lines {
		assert.Contains(t, line, `"owner":"`+w.org.String()+`"`)
		assert.Contains(t, line, `"kind":"data_loss"`)
		assert.NotContains(t, line, secret)
	}

	due, err = w.store.TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	assert.Len(t, due, 2, "the right root key opens them")
	assert.Zero(t, held())
}

// TestCoworkSealing_NoLogOrErrorNamesTextOrAKey breaks rows and the
// root key under a store whose log is read, and finds neither what a
// page says nor a space key in the log or in an error.
func TestCoworkSealing_NoLogOrErrorNamesTextOrAKey(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "seallog")
	var log lockedBuffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(was) })

	keys, err := w.store.SpaceKeys(ctx)
	require.NoError(t, err)
	var said []string
	note := func(err error) {
		require.Error(t, err)
		said = append(said, err.Error())
	}
	_, err = w.store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: "x", Body: text(secret + "\x00")})
	note(err)
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "text the database would not have kept is refused: %v", err)
	execSQL(t, w.pool, `UPDATE cowork_nodes SET body_sealed = body_sealed || '\x00' WHERE id = $1`, w.page)
	_, err = w.store.Node(ctx, w.org, w.page)
	note(err)
	for _, k := range keys {
		_, err := w.store.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, w.store.Seal(ctx), "a row that does not open does not stop the others")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE key_version = 1`), "it is left as it is")
	note(w.store.Unseal(ctx))
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	stopped, cancel := context.WithCancel(ctx)
	documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(root)).RunSealing(stopped, time.Hour, true, func(map[string]int64) { cancel() })

	written := log.String() + strings.Join(said, "\n")
	assert.Contains(t, written, "a sealed row does not open", "the log was read")
	assert.Contains(t, written, w.page, "the row is named by its page")
	assert.NotContains(t, written, secret)
	wrapped, err := w.pool.Query(ctx, `SELECT wrapped FROM cowork_space_keys`)
	require.NoError(t, err)
	all, err := pgx.CollectRows(wrapped, pgx.RowTo[string])
	require.NoError(t, err)
	require.Len(t, all, 6)
	for _, one := range all {
		opened, err := fileRoot(t).Unwrap(ctx, one)
		require.NoError(t, err)
		key := opened[len(opened)-32:]
		for _, form := range []string{string(key), hex.EncodeToString(key), base64.StdEncoding.EncodeToString(key), fmt.Sprint(key), one} {
			assert.NotContains(t, written, form)
		}
		assert.Empty(t, holding(t, w.pool, hex.EncodeToString(key), base64.StdEncoding.EncodeToString(key)), "nor is a key stored")
	}
}

// TestCoworkCommand_ShowsRotatesRewrapsAndUnsealsAsADeploymentDoes runs
// the four commands through the root command, over a key file.
func TestCoworkCommand_ShowsRotatesRewrapsAndUnsealsAsADeploymentDoes(t *testing.T) {
	w := newSealedWorld(t, "sealcli")
	run := coworkCommand(t, os.Getenv("GARAM_TEST_DATABASE_URL"))

	out, err := run("status")
	require.NoError(t, err)
	for _, table := range plainTables() {
		if slices.Contains(wordTables, table) {
			assert.Regexp(t, table+`: \d+ rows in plaintext, of what bots are told and orders say, which nothing seals yet\n`, out)
			continue
		}
		assert.Contains(t, out, table+": 0 rows in plaintext\n")
	}
	assert.Contains(t, out, w.org.String()+": version 1 seals new writes\n")
	assert.NotContains(t, out, secret)

	_, err = run("rotate", "--owner", grnOf("org", "nobody").String())
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "%v", err)
	out, err = run("rotate", "--owner", w.org.String())
	require.NoError(t, err)
	assert.Equal(t, w.org.String()+": version 2 seals new writes\n", out, "one owner's key alone is rotated")
	out, err = run("status")
	require.NoError(t, err)
	assert.Contains(t, out, w.org.String()+": version 1 its rows are being sealed again\n")

	before := countRows(t, w.pool, `SELECT count(DISTINCT wrapped) FROM cowork_space_keys`)
	execSQL(t, w.pool, `CREATE TABLE sealing_kept AS SELECT wrapped FROM cowork_space_keys`)
	t.Cleanup(func() { execSQL(t, w.pool, `DROP TABLE IF EXISTS sealing_kept`) })
	out, err = run("rewrap")
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf("rewrapped %d space keys\n", before), out)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys JOIN sealing_kept USING (wrapped)`), "each is wrapped anew")
	read := w.everything(documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)))
	assert.Contains(t, read, secret)

	out, err = run("unseal")
	require.NoError(t, err)
	assert.Equal(t, "every cowork row but those of files in the store is in plaintext; tasks have no plaintext form and are left sealed\n", out)
	for _, table := range plainTables() {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table+` WHERE key_version > 0`), table)
	}
	assert.JSONEq(t, read, w.everything(w.store))
}

// TestCoworkSealing_ACopysNameThatDoesNotOpenLeavesItsNotice holds
// that one copy's name costs its notice the name and the list nothing.
func TestCoworkSealing_ACopysNameThatDoesNotOpenLeavesItsNotice(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "copyname")
	ada := w.owner
	execSQL(t, w.pool, `INSERT INTO cowork_notices (copy_id, comment_id, user_grn, by_grn, kind)
		SELECT m.copy_id, m.id, $1, $2, 'mentioned' FROM cowork_comments m
		JOIN cowork_copies c ON c.id = m.copy_id WHERE c.owner_grn = $1 LIMIT 1`, ada.String(), w.sender.String())
	ask := document.NoticeQuery{Who: ada, OwnCopies: true, Max: 10}
	told, err := w.store.Notices(ctx, ask)
	require.NoError(t, err)
	require.Len(t, told, 1)
	require.Contains(t, told[0].Title, secret+" copy")

	execSQL(t, w.pool, `UPDATE cowork_copies SET name_sealed = name_sealed || '\x00' WHERE owner_grn = $1`, ada.String())

	told, err = w.store.Notices(ctx, ask)
	require.NoError(t, err)
	require.Len(t, told, 1)
	assert.Empty(t, told[0].Title)
}

// TestMigration000186_GoesBackOnlyOnceEveryRowIsUnsealed takes the
// migration back over a sealed page, which it refuses, and over the
// same page unsealed, which the release before reads.
func TestMigration000186_GoesBackOnlyOnceEveryRowIsUnsealed(t *testing.T) {
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000186")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(180))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	acme, ada := orgRootGRN("mig186"), "grn:root/iam/user/ada"
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig186', now(), now())`, acme.String())
	const old = "c0000000-0000-0000-0000-000000000001"
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, body, kind, author_grn, editor_grn, size, position)
		VALUES ($1, $2, 'Written before', 'as it was', 'page', $3, $3, 0, 'a')`, old, acme.String(), ada)
	execSQL(t, p, `INSERT INTO cowork_files (node_id, media_type, data) VALUES ($1, 'text/plain', 'kept')`, old)
	require.NoError(t, m.Migrate(lastPageMigration(t)), "the store is that of the last migration")

	store := documentpg.New(p, yjsEngine(t), spaceKeys(t))
	page, err := store.Node(ctx, acme, old)
	require.NoError(t, err)
	assert.Equal(t, "as it was", page.Body, "a row written before reads as it stands")
	require.NoError(t, store.Seal(ctx))
	require.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE title <> '' OR body <> ''`), "it is sealed")

	err = m.Migrate(185)
	require.Error(t, err, "the way back stops while a row is sealed")
	assert.Contains(t, err.Error(), "garam cowork unseal")
	require.NoError(t, m.Force(186))
	require.NoError(t, m.Migrate(lastPageMigration(t)), "back to the server that unseals")
	require.NoError(t, store.Unseal(ctx))
	require.NoError(t, m.Migrate(185))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_nodes n JOIN cowork_files f ON f.node_id = n.id
		WHERE n.title = 'Written before' AND n.body = 'as it was' AND f.media_type = 'text/plain' AND f.data = 'kept'`),
		"the release before reads the page as it was")
	require.NoError(t, m.Migrate(186), "and the way up goes over it again")
}

// TestCoworkHTTP_AnswersUnavailableWhileTheRootKeyIsOutOfReach holds
// what a person sees of an outage: 503, and no text of the page.
func TestCoworkHTTP_AnswersUnavailableWhileTheRootKeyIsOutOfReach(t *testing.T) {
	root := &watchedRoot{Root: fileRoot(t)}
	h := newCoworkHTTPOver(t, seal.NewKeyring(root))
	root.down.Store(true)
	status, _, out := h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/pages", map[string]any{"title": secret, "kind": "page"})
	assert.Equal(t, http.StatusServiceUnavailable, status, out)
	assert.NotContains(t, fmt.Sprint(out), secret)
	root.down.Store(false)
	require.Eventually(t, func() bool {
		status, _, _ = h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/pages", map[string]any{"title": "Plans", "kind": "page"})
		return status == http.StatusCreated
	}, 15*time.Second, 200*time.Millisecond)
	status, _, out = h.do("ada", http.MethodGet, "/v1/orgs/acme/cowork/search?q=plans", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, slices.ContainsFunc(anys(out["nodes"]), func(v any) bool { return strings.Contains(fmt.Sprint(v), "Plans") }),
		"the search reads sealed titles: %v", out)
}

func anys(v any) []any { list, _ := v.([]any); return list }

// TestCoworkSealing_TheRealTransitWrapsTheSpaceKeysUnderItsPolicyAlone
// seals under a cowork-root key in the stack's OpenBao, with a token
// that holds the three paths deployment-needs.md §Cowork root key names
// and no other, through a rotation of the root and out of its reach.
func TestCoworkSealing_TheRealTransitWrapsTheSpaceKeysUnderItsPolicyAlone(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "sealtransit")
	key := newSigningKeyGranting(t, newOpenBao(t), "encrypt/cowork-root", "decrypt/cowork-root", "rewrap/cowork-root")
	path := key.mount + "/keys/cowork-root"
	key.bao.call(t, key.bao.root, http.MethodPost, path, map[string]string{"type": "aes256-gcm96"})
	proxy := newPGProxy(t, strings.TrimPrefix(key.bao.addr, "https://"))
	_, port, err := net.SplitHostPort(proxy.addr())
	require.NoError(t, err)
	store := func() *documentpg.Store {
		root, err := transit.NewRoot(transit.Settings{
			Address: "https://" + net.JoinHostPort("localhost", port), CAFile: key.bao.caFile, TokenFile: key.tokenFile, Mount: key.mount, Key: "cowork-root",
		})
		require.NoError(t, err)
		return documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(root))
	}
	page, err := store().CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: secret})
	require.NoError(t, err)
	assert.Empty(t, found(t, w.pool, secret))

	key.bao.call(t, key.bao.root, http.MethodPost, path+"/rotate", nil)
	keys, err := store().SpaceKeys(ctx)
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.NoError(t, store().Rewrap(ctx, keys[0]))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE wrapped LIKE 'vault:v2:%'`))
	key.bao.call(t, key.bao.root, http.MethodPost, path+"/config", map[string]int{"min_decryption_version": 2})
	read, err := store().Node(ctx, w.org, page.ID)
	require.NoError(t, err, "the root's first version is not needed any more")
	assert.Equal(t, secret, read.Title)

	misnamed, err := transit.NewRoot(transit.Settings{
		Address: key.bao.addr, CAFile: key.bao.caFile, TokenFile: key.tokenFile, Mount: key.mount, Key: "cowork-rot",
	})
	require.NoError(t, err)
	_, err = documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(misnamed)).CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{
		Title: secret, Properties: document.Properties{"when": whenOf(t, time.Now().Add(time.Hour)), "attendees": attendeesOf(t, grnOf("bot", "one").String())},
	})
	require.Error(t, err, "a misnamed root key seals nothing")
	_, err = store().CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{
		Title: secret, Properties: document.Properties{"when": whenOf(t, time.Now().Add(time.Hour)), "attendees": attendeesOf(t, grnOf("bot", "one").String())},
	})
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE cowork_wakes SET at = now() - interval '1 second'`)
	due, err := documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(misnamed)).TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	assert.Empty(t, due)
	due, err = store().TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	assert.Len(t, due, 1, "nor does it lose a wake")

	open, closed := store(), store()
	_, err = open.Node(ctx, w.org, page.ID)
	require.NoError(t, err)
	proxy.cut()
	_, err = open.ChangeNode(ctx, w.org, w.owner.String(), page.ID, document.NodeChange{Body: text(secret), Version: page.Version})
	assert.NoError(t, err, "a process that opened the key goes on")
	_, err = closed.Node(ctx, w.org, page.ID)
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	assert.Empty(t, found(t, w.pool, secret))
}

// TestCoworkSealing_APodsIdentityHoldsTheRootKeyInANamespaceAndNoMore
// holds the login the chart renders (ADR-0379 decision 11) against a
// real OpenBao with a namespace: a projected token logs in, the token
// granted wraps, opens and rewraps and does nothing else, and one that
// lapsed is replaced by a login with the token the kubelet renewed.
func TestCoworkSealing_APodsIdentityHoldsTheRootKeyInANamespaceAndNoMore(t *testing.T) {
	ctx := context.Background()
	b := newOpenBao(t).inNamespace(t)
	key := newSigningKeyGranting(t, b, "encrypt/cowork-root", "decrypt/cowork-root", "rewrap/cowork-root")
	b.call(t, b.root, http.MethodPost, key.mount+"/keys/cowork-root", map[string]string{"type": "aes256-gcm96"})
	auth := newJWTAuth(t, b, key)
	tap := newOpenBaoTap(t, b)
	identity := filepath.Join(t.TempDir(), "token")
	projectIdentity := func() string {
		raw, err := os.ReadFile(auth.identityFile(t, identityAudience))
		require.NoError(t, err)
		next := identity + ".next"
		require.NoError(t, os.WriteFile(next, raw, 0o600))
		require.NoError(t, os.Chmod(next, 0o640))
		require.NoError(t, os.Rename(next, identity))
		return string(raw)
	}
	first := projectIdentity()
	settings := transit.Settings{
		Address: tap.address, CAFile: tap.caFile, Namespace: b.namespace, IdentityFile: identity,
		AuthMount: auth.mount, AuthRole: auth.role, Mount: key.mount, Key: "cowork-root",
	}
	root, err := transit.NewRoot(settings)
	require.NoError(t, err)

	wrapped, err := root.Wrap(ctx, []byte(secret))
	require.NoError(t, err)
	b.call(t, b.root, http.MethodPost, key.mount+"/keys/cowork-root/rotate", nil)
	wrapped, err = root.Rewrap(ctx, wrapped)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(wrapped, "vault:v2:"), "rewrapped under the root's new version")
	opened, err := root.Unwrap(ctx, wrapped)
	require.NoError(t, err)
	assert.Equal(t, secret, string(opened))
	assert.Equal(t, []string{first}, tap.identities(), "one login served the three")

	granted := tap.token()
	for _, denied := range []struct{ method, path string }{
		{http.MethodGet, key.mount + "/keys/cowork-root"},
		{http.MethodPost, key.mount + "/keys/cowork-root/rotate"},
		{http.MethodPost, key.mount + "/keys/cowork-root/config"},
		{http.MethodDelete, key.mount + "/keys/cowork-root"},
		{http.MethodPost, key.mount + "/datakey/plaintext/cowork-root"},
		{http.MethodPost, key.mount + "/sign/messages"},
		{http.MethodGet, "sys/mounts"},
	} {
		req, err := http.NewRequest(denied.method, b.addr+"/v1/"+denied.path, strings.NewReader("{}"))
		require.NoError(t, err)
		status, _ := b.send(t, req, granted)
		assert.Equal(t, http.StatusForbidden, status, "%s %s", denied.method, denied.path)
	}

	second := projectIdentity()
	require.NotEqual(t, first, second)
	time.Sleep((leaseSeconds + 1) * time.Second)
	req, err := http.NewRequest(http.MethodGet, b.addr+"/v1/auth/token/lookup-self", http.NoBody)
	require.NoError(t, err)
	status, _ := b.send(t, req, granted)
	require.Equal(t, http.StatusForbidden, status, "the first token has lapsed")
	_, err = root.Unwrap(ctx, wrapped)
	require.NoError(t, err, "a lapsed token is replaced by a login")
	assert.Equal(t, []string{first, second}, tap.identities(), "the login presents the renewed identity")

	outside := settings
	outside.Namespace = ""
	elsewhere, err := transit.NewRoot(outside)
	require.NoError(t, err)
	_, err = elsewhere.Unwrap(ctx, wrapped)
	require.Error(t, err, "the control: the role is not in the root namespace")
}
