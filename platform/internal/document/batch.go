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

// The most edits, and bytes of their texts, that wait to be one write
// of a bot's to a page, with those being written. One past them is to
// be sent again; a lone edit of any size an edit may have is taken.
const (
	MaxBatchEdits = 100
	MaxBatchBytes = 1 << 20
)

// Batcher makes what a bot sends a page within BotWriteEvery one write
// (ADR-0356 decision 13). The first is written at once and what comes
// while it may not write again waits, and is written together. Each
// edit is answered on its own.
type Batcher struct {
	store EditStore

	mu      sync.Mutex
	waiting map[batchKey]*batch
}

// batchKey names what is batched. reach follows from the page.
type batchKey struct{ org, bot, page, reach string }

// batch is what a bot sent a page: the edits that wait, and how many
// and how large they are with those in hand.
type batch struct {
	edits []*pendingEdit
	count int
	bytes int
}

type pendingEdit struct {
	edit  PageEdit
	bytes int
	done  chan EditAnswer
}

// size is the bytes of the text an edit carries, and of the names of
// its blocks.
func (p PageEdit) size() int {
	n := len(p.Why.Note)
	for _, b := range p.Blocks {
		n += len(b.Block) + len(b.After)
		if b.Was != nil {
			n += len(*b.Was)
		}
		if b.Text != nil {
			n += len(*b.Text)
		}
	}
	return n
}

// NewBatcher constructs a Batcher writing to store.
func NewBatcher(store EditStore) *Batcher {
	return &Batcher{store: store, waiting: map[batchKey]*batch{}}
}

// Edit writes a bot's edit of a page, with those it sends meanwhile,
// and answers what became of it. An edit whose caller leaves before it
// is taken is not written, and one past what waits answers RetryFull.
func (b *Batcher) Edit(ctx context.Context, org grn.GRN, bot, page, reach string, edit PageEdit) (EditAnswer, error) {
	key := batchKey{org: org.String(), bot: bot, page: page, reach: reach}
	p := &pendingEdit{edit: edit, bytes: edit.size(), done: make(chan EditAnswer, 1)}
	b.mu.Lock()
	held, running := b.waiting[key]
	if !running {
		held = &batch{}
		b.waiting[key] = held
	}
	if held.count > 0 && (held.count == MaxBatchEdits || held.bytes+p.bytes > MaxBatchBytes) {
		b.mu.Unlock()
		return EditAnswer{Reason: RetryFull, RetryAt: time.Now().Add(BotWriteEvery)}, nil
	}
	held.edits = append(held.edits, p)
	held.count, held.bytes = held.count+1, held.bytes+p.bytes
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

// take answers the edits that wait under held, which are in hand from
// then on.
func (b *Batcher) take(held *batch) []*pendingEdit {
	b.mu.Lock()
	defer b.mu.Unlock()
	edits := held.edits
	held.edits = nil
	return edits
}

// run writes what waits under key until nothing does.
func (b *Batcher) run(ctx context.Context, org grn.GRN, key batchKey) {
	b.mu.Lock()
	held := b.waiting[key]
	b.mu.Unlock()
	for {
		b.mu.Lock()
		if len(held.edits) == 0 {
			delete(b.waiting, key)
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
		b.write(ctx, org, key, held)
	}
}

// write writes what waits under held, taking in what comes while the
// bot may not write the page again.
func (b *Batcher) write(ctx context.Context, org grn.GRN, key batchKey, held *batch) {
	ctx, cancel := context.WithTimeout(ctx, batchTimeout)
	defer cancel()
	taken := b.take(held)
	if len(taken) == 0 {
		// Its caller left.
		return
	}
	for {
		edits := make([]PageEdit, len(taken))
		for i, p := range taken {
			edits[i] = p.edit
		}
		answers, wait, err := b.store.EditBlocks(ctx, org, key.bot, key.page, key.reach, true, edits)
		if err == nil && wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				err = errorx.Wrap(ctx.Err(), "edit page", errorx.KindUnavailable)
			}
			if err == nil {
				taken = append(taken, b.take(held)...)
				continue
			}
		}
		b.mu.Lock()
		for _, p := range taken {
			held.count, held.bytes = held.count-1, held.bytes-p.bytes
		}
		b.mu.Unlock()
		for i, p := range taken {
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
	held := b.waiting[key]
	if held == nil {
		return
	}
	for i, waits := range held.edits {
		if waits == p {
			held.edits = append(held.edits[:i:i], held.edits[i+1:]...)
			held.count, held.bytes = held.count-1, held.bytes-p.bytes
			return
		}
	}
}
