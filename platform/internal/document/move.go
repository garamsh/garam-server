package document

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrMoveChanged is a confirmed move that would no longer change access
// as its preview said (ADR-0429 decision 5).
var ErrMoveChanged = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.move_changed",
	"what the move would change is no longer what was confirmed", nil)

// MoveEffect is what a move changes of who may reach the page.
type MoveEffect struct {
	ChangesAccess bool
	// Stamp names the change: two moves that change the same have the
	// same stamp.
	Stamp string
}

// Access is who reaches a page as the pages stand: the pages shared only
// to those listed that it is or is under, and the shares that reach it.
type Access struct {
	Listed []string
	Shares []ShareDraft
}

// EffectOf is what changes between a page's access before a move and
// after it, everyone being the role every member of the organization
// holds. A share that gives a member no more than that role changes
// nothing.
func EffectOf(before, after Access, everyone ShareRole) MoveEffect {
	given := func(shares []ShareDraft) map[string]int {
		out := map[string]int{}
		for _, s := range shares {
			if g, err := grn.Parse(s.Recipient); err == nil && g.ServiceType != "bot" && s.Role.rank() <= everyone.rank() {
				continue
			}
			out[s.Recipient] = max(out[s.Recipient], s.Role.rank())
		}
		return out
	}
	var changed []string
	for _, id := range before.Listed {
		if !slices.Contains(after.Listed, id) {
			changed = append(changed, "leaves "+id)
		}
	}
	for _, id := range after.Listed {
		if !slices.Contains(before.Listed, id) {
			changed = append(changed, "joins "+id)
		}
	}
	was, is := given(before.Shares), given(after.Shares)
	all := maps.Clone(was)
	maps.Copy(all, is)
	for who := range all {
		if was[who] != is[who] {
			changed = append(changed, "share "+who+" "+strconv.Itoa(was[who])+" "+strconv.Itoa(is[who]))
		}
	}
	slices.Sort(changed)
	sum := sha256.Sum256([]byte(strings.Join(changed, "\n")))
	return MoveEffect{ChangesAccess: len(changed) > 0, Stamp: hex.EncodeToString(sum[:])}
}
