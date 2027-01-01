package document

import (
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
