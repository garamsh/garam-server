package postgres

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// Whom a comment tells (garam ADR-0379 decision 8): whom it newly
// mentions, and, where it is a reply, everyone else with a comment in
// the conversation, each where they may read the page. No notice wakes a
// bot (decision 9).

// telling is a comment about to be written.
type telling struct {
	id, thread    pgtype.UUID
	author        string
	before, after string
	// changes is whether the comment stands already.
	changes bool
}

// told is whom a comment tells.
type told struct {
	mentioned, replied []string
	// dropped are told nothing any more.
	dropped []string
	// unreached are newly mentioned and not told.
	unreached []string
}

// tells works out whom w tells, refusing a mention the writer may not
// make. It answers before anything is written, since a comment that
// tells someone nobody was asked about is written again.
func (c *commented) tells(ctx context.Context, t document.CommentTelling, w telling) (told, error) {
	mentions := document.NewMentions(w.author, w.before, w.after)
	for _, who := range mentions {
		if err := t.Refused[who]; err != nil {
			return told{}, err
		}
	}
	var writers []string
	if w.id != w.thread {
		all, err := c.q.ThreadAuthors(ctx, w.thread)
		if err != nil {
			return told{}, pgxerr.Classify(err, "read who wrote in the conversation", nil, nil)
		}
		writers = without(all, w.author)
	}
	out := told{dropped: document.NewMentions(w.author, w.after, w.before)}
	if w.changes {
		// A reply told its conversation when it was written; what changes
		// is only whoever is mentioned no more.
		writers = slices.DeleteFunc(writers, func(who string) bool { return !slices.Contains(out.dropped, who) })
	}
	writers = without(writers, mentions...)
	reads, err := c.readers(ctx, t, slices.Concat(mentions, writers))
	if err != nil {
		return told{}, err
	}
	for _, who := range mentions {
		if reads[who] && len(out.mentioned) < document.MaxMentions {
			out.mentioned = append(out.mentioned, who)
		} else {
			out.unreached = append(out.unreached, who)
		}
	}
	for _, who := range writers {
		if reads[who] {
			out.replied = append(out.replied, who)
		}
	}
	out.dropped = without(out.dropped, out.replied...)
	return out, nil
}

// tell keeps what w tells, once its comment stands. Whoever is mentioned
// no more is told nothing of it, or of a reply where one tells them.
func (c *commented) tell(ctx context.Context, w telling, t told) error {
	moved, err := c.q.moved(ctx, c.org)
	if err != nil {
		return err
	}
	if moved {
		return c.events(ctx, w, t)
	}
	at := commentPlace{comment: w.id, copy: c.id}
	if c.node != nil {
		at = commentPlace{comment: w.id, node: c.id}
	}
	if err := tellOfComment(ctx, c.q, at, w.author, document.NoticeMentioned, t.mentioned); err != nil {
		return err
	}
	if err := tellOfComment(ctx, c.q, at, w.author, document.NoticeReplied, t.replied); err != nil {
		return err
	}
	if len(t.dropped) == 0 {
		return nil
	}
	return takeBackNotices(ctx, c.q, w.id, t.dropped)
}

// commentLocator is the place of the comment id on its link.
func commentLocator(id pgtype.UUID) string { return "comment=" + uuidString(id) }

// events tells what w tells as events.
func (c *commented) events(ctx context.Context, w telling, t told) error {
	link, place := eventLink(c.org, c.id), commentLocator(w.id)
	for _, e := range []struct {
		kind string
		whom []string
	}{{orgservice.Mentioned, t.mentioned}, {orgservice.Replied, t.replied}, {orgservice.Gone, t.dropped}} {
		if err := addEvents(ctx, c.q, c.org, e.kind, link, place, w.author, e.whom); err != nil {
			return err
		}
	}
	return nil
}

// takeBack takes back what each of the comments told: the notices of
// one, or, once moved, a gone to whoever a comment of the conversation
// may have told. One that told nobody takes nothing back.
func (c *commented) takeBack(ctx context.Context, thread pgtype.UUID, body string, comments ...pgtype.UUID) error {
	moved, err := c.q.moved(ctx, c.org)
	if err != nil {
		return err
	}
	if !moved {
		for _, id := range comments {
			if err := takeBackNotices(ctx, c.q, id, nil); err != nil {
				return err
			}
		}
		return nil
	}
	writers, err := c.q.ThreadAuthors(ctx, thread)
	if err != nil {
		return pgxerr.Classify(err, "read who wrote in the conversation", nil, nil)
	}
	whom := append(writers, document.NewMentions("", "", body)...)
	for _, id := range comments {
		// Nobody is left out as who did it: a comment deleted by another
		// may have told its writer of a reply.
		if err := addEvents(ctx, c.q, c.org, orgservice.Gone, eventLink(c.org, c.id), commentLocator(id), "", whom); err != nil {
			return err
		}
	}
	return nil
}
