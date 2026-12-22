package document

import (
	"context"
	"sync"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// batchTimeout bounds one write of a batch: the wait for the bot's last
// write to the page to be BotWriteEvery old, and the write.
const batchTimeout = 30 * time.Second

// Batcher makes what a bot sends a page within BotWriteEvery one write
// (ADR-0356 decision 13). The first is written at once and what comes
// while it may not write again waits, and is written together. Each
// edit is answered on its own.
type Batcher struct {
	store EditStore

	mu      sync.Mutex
	waiting map[batchKey][]*pendingEdit
}

type batchKey struct{ org, bot, page string }

type pendingEdit struct {
	edit PageEdit
	done chan EditAnswer
}

// NewBatcher constructs a Batcher writing to store.
func NewBatcher(store EditStore) *Batcher {
	return &Batcher{store: store, waiting: map[batchKey][]*pendingEdit{}}
}

// Edit writes a bot's edit of a page, with those it sends meanwhile, and
// answers what became of it. An edit whose caller leaves before it is
// taken is not written.
func (b *Batcher) Edit(ctx context.Context, org grn.GRN, bot, page string, edit PageEdit) (EditAnswer, error) {
	key := batchKey{org: org.String(), bot: bot, page: page}
	p := &pendingEdit{edit: edit, done: make(chan EditAnswer, 1)}
	b.mu.Lock()
	held, running := b.waiting[key]
	b.waiting[key] = append(held, p)
	b.mu.Unlock()
	if !running {
		// The batch outlives the caller who began it: others may have
		// joined.
		go b.run(context.WithoutCancel(ctx), org, key)
	}
	select {
	case a := <-p.done:
		return a, a.Err
	case <-ctx.Done():
		b.leave(key, p)
		return EditAnswer{}, errorx.Wrap(ctx.Err(), "edit page", errorx.KindUnavailable)
	}
}

// run writes what waits under key until nothing does.
func (b *Batcher) run(ctx context.Context, org grn.GRN, key batchKey) {
	for {
		b.mu.Lock()
		batch := b.waiting[key]
		if len(batch) == 0 {
			delete(b.waiting, key)
			b.mu.Unlock()
			return
		}
		b.waiting[key] = nil
		b.mu.Unlock()
		b.write(ctx, org, key, batch)
	}
}

// write writes batch, taking in what comes while the bot may not write
// the page again.
func (b *Batcher) write(ctx context.Context, org grn.GRN, key batchKey, batch []*pendingEdit) {
	ctx, cancel := context.WithTimeout(ctx, batchTimeout)
	defer cancel()
	for {
		edits := make([]PageEdit, len(batch))
		for i, p := range batch {
			edits[i] = p.edit
		}
		answers, wait, err := b.store.EditBlocks(ctx, org, key.bot, key.page, true, edits)
		if err == nil && wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				err = errorx.Wrap(ctx.Err(), "edit page", errorx.KindUnavailable)
			}
			if err == nil {
				b.mu.Lock()
				batch = append(batch, b.waiting[key]...)
				b.waiting[key] = nil
				b.mu.Unlock()
				continue
			}
		}
		for i, p := range batch {
			if err != nil {
				p.done <- EditAnswer{Err: err}
			} else {
				p.done <- answers[i]
			}
		}
		return
	}
}

// leave takes back an edit that waits still.
func (b *Batcher) leave(key batchKey, p *pendingEdit) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, held := range b.waiting[key] {
		if held == p {
			b.waiting[key] = append(b.waiting[key][:i:i], b.waiting[key][i+1:]...)
			return
		}
	}
}
