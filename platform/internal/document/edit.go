package document

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// A bot changes a page with one operation, by the IDs of its blocks,
// beside whatever people are writing: the answer is that it was
// applied, or that it is to be sent again (ADR-0356 decision 13).

// The bounds of an edit and of a bot's writing.
const (
	MaxEditBlocks      = 200
	MaxEditTextRunes   = 8192
	MaxChangeNoteRunes = 200
	// WritingFor is how long a block a bot changed is marked as being
	// written by it.
	WritingFor = 3 * time.Minute
	// BotWriteEvery is the least time between two writes of one bot to
	// one page: what it sends in between is one write.
	BotWriteEvery = 2 * time.Second
	// BotWritesPerMinute is how often one bot writes in an organization.
	BotWritesPerMinute = 60
)

// Sentinel errors of an edit by blocks.
var (
	ErrEdit = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.edit",
		fmt.Sprintf("an edit is 1 to %d blocks: each names a block once with what it was, and its new text of one line, "+
			"or only holds text to put after a block", MaxEditBlocks), map[string]string{"max": strconv.Itoa(MaxEditBlocks)})
	ErrNote = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.note",
		fmt.Sprintf("a note is at most %d characters", MaxChangeNoteRunes), map[string]string{"max": strconv.Itoa(MaxChangeNoteRunes)})
	ErrNoBlocks = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.no_blocks",
		"only a page is read and changed by its blocks", nil)
	ErrBotWrites = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.bot_writes",
		fmt.Sprintf("a bot writes at most %d times a minute in an organization", BotWritesPerMinute),
		map[string]string{"max": strconv.Itoa(BotWritesPerMinute)})
)

// BlockEdit changes one block: with Block, Was and Text it is replaced,
// with Block and Was removed, and with Text alone a new one is put
// after After, first where that is empty.
type BlockEdit struct {
	Block, After string
	Was, Text    *string
}

// PageEdit is one edit of a page's blocks.
type PageEdit struct {
	Blocks []BlockEdit
	Why    Cause
	// Named are the lines the page is to hold at its end once the edit is
	// applied, where it does not hold them already.
	Named []string
}

// RetryReason is why an edit is to be sent again.
type RetryReason string

// The reasons an edit is not applied.
const (
	// RetryWriting is a block another bot is writing.
	RetryWriting RetryReason = "writing"
	// RetryChanged is a block that no longer says what the edit read.
	RetryChanged RetryReason = "changed"
	// RetryFull is an edit past what waits to be written with others
	// (Batcher).
	RetryFull RetryReason = "full"
)

// EditAnswer is what became of an edit: applied, with the page's
// version, or to be sent again for Reason, over Blocks.
type EditAnswer struct {
	Version int
	Reason  RetryReason
	// RetryAt is when the other bot's mark ends, where Reason is
	// RetryWriting, and when the page is written next where it is
	// RetryFull.
	RetryAt time.Time
	Blocks  []string
	// Err refuses this edit, whatever became of those written with it.
	Err error
}

// Applied says whether the edit was.
func (a EditAnswer) Applied() bool { return a.Reason == "" && a.Err == nil }

// WritingMark is the blocks of a page a bot is writing, until a time.
type WritingMark struct {
	By     string
	Blocks []string
	Until  time.Time
}

// Note checks a note a writer gives with a change.
func Note(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxChangeNoteRunes || !text(s) {
		return "", ErrNote
	}
	return s, nil
}

// Check refuses an edit that is not well formed.
func (p PageEdit) Check() error {
	if len(p.Blocks) == 0 || len(p.Blocks) > MaxEditBlocks {
		return ErrEdit
	}
	seen := map[string]bool{}
	for _, b := range p.Blocks {
		if b.Text != nil && (strings.ContainsAny(*b.Text, "\r\n") || utf8.RuneCountInString(*b.Text) > MaxEditTextRunes) {
			return ErrEdit
		}
		if b.Block == "" {
			if b.Text == nil || b.Was != nil {
				return ErrEdit
			}
			continue
		}
		if b.Was == nil || b.After != "" || seen[b.Block] {
			return ErrEdit
		}
		seen[b.Block] = true
	}
	return nil
}

// touches are the blocks the edit changes: a line put first takes the
// name of the first.
func (p PageEdit) touches() []string {
	var out []string
	for _, b := range p.Blocks {
		id := b.Block
		if id == "" && b.After == "" {
			id = FirstBlock
		}
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// plan answers the steps the edit makes over blocks, whose lines are
// lines, and the body they leave, or the blocks that no longer hold
// what it read.
func (p PageEdit) plan(blocks []Block, lines []string) (steps []Op, body string, changed []string) {
	at := make(map[string]int, len(blocks))
	plan := make([]linePlan, len(blocks))
	for i, b := range blocks {
		at[b.ID] = i
		plan[i].text = lines[i]
	}
	var first []string
	for _, b := range p.Blocks {
		if b.Block == "" {
			if b.After == "" {
				first = append(first, *b.Text)
			} else if i, ok := at[b.After]; ok {
				plan[i].added = append(plan[i].added, *b.Text)
			} else {
				changed = append(changed, b.After)
			}
			continue
		}
		i, ok := at[b.Block]
		switch {
		case !ok || strings.TrimSuffix(*b.Was, "\r") != blocks[i].Text:
			changed = append(changed, b.Block)
		case b.Text == nil:
			plan[i].removed = true
		default:
			plan[i].text = *b.Text + lines[i][len(blocks[i].Text):]
		}
	}
	if len(changed) > 0 {
		return nil, "", changed
	}
	steps, body = planDelta(lines, first, plan)
	return steps, body, nil
}

// Edited is a page once the edits written together are applied: the one
// update they make, nil where they change nothing, the body it leaves
// and the blocks changed that still stand, with what became of each.
type Edited struct {
	Update  []byte
	Body    string
	Blocks  []string
	Answers []EditAnswer
}

// ApplyEdits applies edits one after another to the page whose state is
// s. others are the marks of the bots other than the writer; a person's
// edit is given none, since no mark refuses a person.
func ApplyEdits(e Engine, s LiveState, others []WritingMark, edits []PageEdit) (Edited, error) {
	d, err := open(e, s)
	if err != nil {
		return Edited{}, err
	}
	defer d.Close()
	from, err := d.StateVector()
	if err != nil {
		return Edited{}, err
	}
	out := Edited{Answers: make([]EditAnswer, len(edits))}
	if out.Body, err = d.Text(); err != nil {
		return Edited{}, err
	}
	blocks, err := blocksOf(d)
	if err != nil {
		return Edited{}, err
	}
	touched := map[string]bool{}
	written := false
	for i, edit := range edits {
		answer := &out.Answers[i]
		if answer.Err = edit.Check(); answer.Err != nil {
			continue
		}
		for _, m := range others {
			for _, id := range edit.touches() {
				if !slices.Contains(m.Blocks, id) {
					continue
				}
				answer.Reason = RetryWriting
				answer.Blocks = append(answer.Blocks, id)
				if m.Until.After(answer.RetryAt) {
					answer.RetryAt = m.Until
				}
			}
		}
		if answer.Reason != "" {
			continue
		}
		steps, body, changed := edit.plan(blocks, strings.Split(out.Body, "\n"))
		if len(changed) > 0 {
			answer.Reason, answer.Blocks = RetryChanged, changed
			continue
		}
		// Held to the bound with its named lines before anything is
		// written, so that one edit is refused and not the write.
		var named string
		if len(steps) > 0 {
			named = namedLines(body, edit.Named)
		}
		if answer.Err = BodyOf(NodePage, body+named); answer.Err != nil {
			continue
		}
		if len(steps) > 0 {
			if _, err := d.Edit(steps); err != nil {
				return Edited{}, err
			}
			written = true
		}
		was := make(map[string]bool, len(blocks))
		for _, b := range blocks {
			was[b.ID] = true
		}
		out.Body = body
		if named != "" {
			if err := out.name(d, named); err != nil {
				return Edited{}, err
			}
		}
		if blocks, err = blocksOf(d); err != nil {
			return Edited{}, err
		}
		for _, id := range edit.touches() {
			touched[id] = true
		}
		for _, b := range blocks {
			if !was[b.ID] {
				touched[b.ID] = true
			}
		}
	}
	for _, b := range blocks {
		if touched[b.ID] {
			out.Blocks = append(out.Blocks, b.ID)
		}
	}
	if written {
		if out.Update, err = d.Diff(from); err != nil {
			return Edited{}, err
		}
	}
	return out, nil
}

// namedLines is what naming lines adds to the end of body, "" where it
// holds them.
func namedLines(body string, lines []string) string {
	want := WithLines(body, lines)
	added, ok := strings.CutPrefix(want, strings.TrimRight(body, "\r\n"))
	if !ok || want == body {
		return ""
	}
	return added
}

// name puts added, which namedLines answered, after the page's last
// block.
func (e *Edited) name(d LiveDoc, added string) error {
	blocks, err := blocksOf(d)
	if err != nil {
		return err
	}
	last := blocks[len(blocks)-1].ID
	after := PageEdit{}
	for _, line := range strings.Split(strings.TrimPrefix(added, "\n"), "\n") {
		after.Blocks = append(after.Blocks, BlockEdit{After: last, Text: &line})
	}
	steps, body, _ := after.plan(blocks, strings.Split(e.Body, "\n"))
	if _, err := d.Edit(steps); err != nil {
		return err
	}
	e.Body = body
	return nil
}

// PageBlocks are the blocks of a page as they stood at one moment.
type PageBlocks struct {
	Version int
	Blocks  []Block
	// Outside is whether outside words are in the page.
	Outside bool
}

// EditStore keeps the edits of pages by their blocks. reach is the home
// page of the bot whose memory a call is on, which it does not leave,
// and "" for the organization's pages, which the memory is none of.
type EditStore interface {
	// Blocks answers a page's blocks and the version they stand at.
	Blocks(ctx context.Context, org grn.GRN, id, reach string) (PageBlocks, error)
	// EditBlocks applies edits to a page as one write of editor's. Where
	// bot is set, a block another bot is writing answers RetryWriting,
	// what is written is marked, and a write sooner than BotWriteEvery
	// after the bot's last one to the page is not made: wait is how long
	// it still has.
	EditBlocks(ctx context.Context, org grn.GRN, editor, id, reach string, bot bool, edits []PageEdit) (answers []EditAnswer, wait time.Duration, err error)
	// AdmitBotWrite counts a write of bot in org, and refuses the one
	// past BotWritesPerMinute.
	AdmitBotWrite(ctx context.Context, org grn.GRN, bot string) error
}
