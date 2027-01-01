package document

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// An errand of a task is the base's, and what it reads of documents is
// Cowork's (garam ADR-0475 decision 18). The base is asked of the errand,
// its task and who is in the task before Cowork is.

// TaskReading is a run of a task's errand as it reads pages.
type TaskReading struct {
	Org grn.GRN
	// Task, Bot and Conversation are what a conversation's reads are kept
	// under.
	Task, Bot    string
	Conversation int
	// Owner and Errand are the run's, by which its owner let it read a
	// page. They are empty where nothing is read by a let.
	Owner, Errand string
	// Linked are the pages the task links.
	Linked []string
	// Readers is everybody in the task, as a page's readers are.
	Readers PageReaders
}

// TaskReaders is the readers of a task people are in, as a page's are
// said: a page covers them where each of them may read it. The errand's
// own bot is left out, which reads for its owner, who is among them.
func TaskReaders(people []string, bot string) PageReaders {
	out := PageReaders{Bots: map[string]bool{}}
	var persons []string
	for _, who := range people {
		g, err := grn.Parse(who)
		switch {
		case err == nil && g.ServiceType == user.ServiceType:
			persons = append(persons, who)
		case who != bot:
			out.Bots[who] = true
		}
	}
	out.Lists = map[string]PageList{"": {Named: persons}}
	return out
}

// TaskErrandRun is a run of a task's errand at work, as the base holds
// it in the transaction of a write on a page: what it reads, and its
// bot as it was named and drawn when it was picked.
type TaskErrandRun struct {
	Reading TaskReading
	BotName string
	BotLook botlook.Look
}

// TaskErrandWrite is what a write on a page in a run of a task's errand
// asks the base (garam-server ADR-0467 decision 16).
type TaskErrandWrite struct {
	// Hold holds the errand's task and the errand until the
	// transaction tx of the write ends, and refuses a run that is not
	// the one at work. What holds the organization's moves has taken
	// them before.
	Hold func(ctx context.Context, tx any) (TaskErrandRun, error)
	// Ask has the errand wait on its owner, who is told of the pages and
	// their readers, once the refused write's transaction is over.
	Ask func(ctx context.Context, pages []ErrandPage) error
}

// TaskErrands is what the base tells of the errands of its tasks, which
// sign what their runs wrote on pages.
type TaskErrands interface {
	SignedErrands(ctx context.Context, tx any, org grn.GRN, ids []string) ([]task.ErrandSigned, error)
}
