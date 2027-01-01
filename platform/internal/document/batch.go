package document

import (
	"context"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/outside"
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

// A large edit that found no room by its bytes has the next turn: until
// turnLasts after it is to be sent again, smaller ones of the same bot
// for the page find no room. Without it a bot that keeps sending small
// ones keeps the large one out for good.
const (
	largeEdit = MaxBatchBytes / 2
	turnLasts = BotWriteEvery
)

// Batcher makes what a bot sends a page within BotWriteEvery one write
// (ADR-0356 decision 13). The first is written at once and what comes
// while it may not write again waits, and is written together. Each
// edit is answered on its own.
type Batcher struct {
	store EditStore

	mu      sync.Mutex
	waiting map[batchKey]*batch
	turns   map[batchKey]*turn
}

// turn is the next place in a batch, kept for a large edit of so many
// bytes until it is taken or given up.
type turn struct {
	bytes int
	up    *time.Timer
}

// batchKey names what is batched. reach follows from the page. writer is
// the run the bot edits in, whose mark the write takes.
type batchKey struct{ org, bot, page, reach, writer string }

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
	return &Batcher{store: store, waiting: map[batchKey]*batch{}, turns: map[batchKey]*turn{}}
}

// Edit writes a bot's edit of a page, with those it sends meanwhile,
// and answers what became of it. An edit whose caller leaves before it
// is taken is not written, and one past what waits answers RetryFull.
func (b *Batcher) Edit(ctx context.Context, org grn.GRN, bot, page, reach string, edit PageEdit) (EditAnswer, error) {
	key := batchKey{org: org.String(), bot: bot, page: page, reach: reach, writer: outside.Writer(ctx)}
	p := &pendingEdit{edit: edit, bytes: edit.size(), done: make(chan EditAnswer, 1)}
	b.mu.Lock()
	held, running := b.waiting[key]
	if !b.admit(key, held, p.bytes) {
		b.mu.Unlock()
		return EditAnswer{Reason: RetryFull, RetryAt: time.Now().Add(BotWriteEvery)}, nil
	}
	if !running {
		held = &batch{}
		b.waiting[key] = held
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

// admit reports whether an edit of so many bytes has room beside held,
// nil where nothing waits, and keeps the next turn for a large one that
// has not. The caller holds b.mu.
func (b *Batcher) admit(key batchKey, held *batch, bytes int) bool {
	next := b.turns[key]
	if next != nil && bytes < next.bytes {
		return false
	}
	if held != nil && held.count > 0 {
		if held.bytes+bytes > MaxBatchBytes {
			if bytes > largeEdit {
				b.keepTurn(key, bytes)
			}
			return false
		}
		if held.count == MaxBatchEdits {
			return false
		}
	}
	if next != nil {
		next.up.Stop()
		delete(b.turns, key)
	}
	return true
}

// keepTurn keeps the next turn under key for an edit of so many bytes,
// in place of the one kept. The caller holds b.mu.
func (b *Batcher) keepTurn(key batchKey, bytes int) {
	if was := b.turns[key]; was != nil {
		was.up.Stop()
	}
	kept := &turn{bytes: bytes}
	kept.up = time.AfterFunc(BotWriteEvery+turnLasts, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.turns[key] == kept {
			delete(b.turns, key)
		}
	})
	b.turns[key] = kept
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
