package api

import (
	"context"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/grn"
)

// titlesKept is how long a page's title is told before it is read again.
const titlesKept = 30 * time.Second

// pageTitles holds, for each organization, the titles of the pages in
// hand, so that they are read once for all who watch it rather than once
// for each. It decides nothing of who may read a page: that is asked of
// each caller before a title is asked here.
type pageTitles struct {
	mu   sync.Mutex
	orgs map[grn.GRN]*orgTitles
}

type orgTitles struct {
	// mu is held over a read, so that callers who miss at once read once.
	mu   sync.Mutex
	held map[string]heldTitle
}

// heldTitle is what a page was read as; found is false for one that has
// no title to tell.
type heldTitle struct {
	title string
	found bool
	until time.Time
}

// of answers the titles of those of ids that have one to tell.
func (t *pageTitles) of(ctx context.Context, store document.NodeStore, org grn.GRN, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	t.mu.Lock()
	at := t.orgs[org]
	if at == nil {
		if t.orgs == nil {
			t.orgs = map[grn.GRN]*orgTitles{}
		}
		at = &orgTitles{held: map[string]heldTitle{}}
		t.orgs[org] = at
	}
	t.mu.Unlock()

	at.mu.Lock()
	defer at.mu.Unlock()
	now := time.Now()
	var unread []string
	for _, id := range ids {
		if h, ok := at.held[id]; !ok || !now.Before(h.until) {
			unread = append(unread, id)
		}
	}
	if len(unread) > 0 {
		read, err := store.PageTitles(ctx, org, unread)
		if err != nil {
			return nil, err
		}
		for id, h := range at.held {
			if !now.Before(h.until) {
				delete(at.held, id)
			}
		}
		for _, id := range unread {
			title, found := read[id]
			at.held[id] = heldTitle{title: title, found: found, until: now.Add(titlesKept)}
		}
	}
	titles := make(map[string]string, len(ids))
	for _, id := range ids {
		if h := at.held[id]; h.found {
			titles[id] = h.title
		}
	}
	return titles, nil
}
