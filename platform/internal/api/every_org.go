package api

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// A list of every organization of the caller's is read one organization
// at a time and says how each went (ADR-0395 decision 7). Each has its
// own policy questions, opening, limits and time, so one that fails
// keeps nothing of the others back.

const (
	// orgReadTime is what one organization has to answer in.
	orgReadTime = 2 * time.Second
	// orgsAtOnce is how many organizations are read side by side.
	orgsAtOnce = 8
)

// noOrg is the part of a list that is of no organization the caller is
// an active member of.
const noOrg = ""

type ownOrg struct {
	grn  grn.GRN
	name string
}

// ownOrgs answers the organizations who is an active member of, by
// name, or the one only names. Any other is not there.
func (s *Server) ownOrgs(ctx context.Context, who grn.GRN, only *string) ([]ownOrg, error) {
	held, err := s.orgs.ListOrgsByMember(ctx, who, listfilter.Filter{})
	if err != nil {
		return nil, err
	}
	out := make([]ownOrg, 0, len(held))
	for _, o := range held {
		if only != nil && o.GRN.Identifier != *only {
			continue
		}
		m, err := s.orgs.GetMember(ctx, o.GRN, who)
		if errorx.IsKind(err, errorx.KindNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if m.SuspendedAt == nil {
			out = append(out, ownOrg{grn: o.GRN, name: o.Name})
		}
	}
	if only != nil && len(out) == 0 {
		return nil, org.ErrOrgNotFound
	}
	slices.SortFunc(out, func(a, b ownOrg) int {
		return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.grn.Identifier, b.grn.Identifier))
	})
	return out, nil
}

// eachOrg reads each of orgs by itself, several at a time and each
// within its own time. It answers what was read, by the organization's
// GRN, and how each went; it fails where every one did.
func eachOrg[T any](s *Server, r *http.Request, orgs []ownOrg, read func(*http.Request, ownOrg) (T, error)) (map[string]T, *apigen.OrgReads, error) {
	within := s.orgReadWithin
	if within == 0 {
		within = orgReadTime
	}
	values, errs := make([]T, len(orgs)), make([]error, len(orgs))
	states := make(apigen.OrgReads, len(orgs))
	free := make(chan struct{}, orgsAtOnce)
	var wg sync.WaitGroup
	for i, o := range orgs {
		free <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-free }()
			ctx, cancel := context.WithTimeout(r.Context(), within)
			defer cancel()
			state := apigen.OrgReadDone
			values[i], errs[i] = read(r.WithContext(ctx), o)
			if errs[i] != nil {
				state = apigen.OrgReadUnavailable
				if ctx.Err() == context.DeadlineExceeded {
					state = apigen.OrgReadSlow
				}
				slog.WarnContext(r.Context(), "an organization is left out of a list",
					slog.String("org", o.grn.String()), slog.String("state", string(state)), slog.String("error", errs[i].Error()))
			}
			states[i] = apigen.OrgRead{Org: o.grn.Identifier, Name: o.name, State: state}
		}()
	}
	wg.Wait()
	out := make(map[string]T, len(orgs))
	for i, o := range orgs {
		if errs[i] == nil {
			out[o.grn.String()] = values[i]
		}
	}
	if len(orgs) > 0 && len(out) == 0 {
		return nil, nil, errorx.Wrap(errs[0], "no organization was read", errorx.KindUnavailable)
	}
	return out, &states, nil
}

// places is where the page before ended in each part of a list of every
// organization, so one that was not read is neither skipped nor told
// twice when it is read again.
type places map[string][2]string

// placesID marks a token as one that holds places.
const placesID = "orgs"

func placesOf(p listfilter.Page) (places, error) {
	out := places{}
	if p.After.IsZero() {
		return out, nil
	}
	if p.After.ID != placesID {
		return nil, listfilter.ErrToken
	}
	if err := json.Unmarshal([]byte(p.After.Key), &out); err != nil || out == nil {
		return nil, listfilter.ErrToken
	}
	return out, nil
}

// after is where part ended, zero at its start.
func (p places) after(part string) listfilter.Cursor {
	at := p[part]
	return listfilter.Cursor{Key: at[0], ID: at[1]}
}

// mergeParts takes a page of size from the heads of parts, each in its
// own order and holding one entry more than a page where it has as
// much, by the order before gives. It answers the token of the next
// page, nil where no part has more.
func mergeParts[T any](parts map[string][]T, size int, at places, before func(a, b T) int, cursor func(T) listfilter.Cursor) ([]T, *string) {
	keys := slices.Sorted(maps.Keys(parts))
	taken := map[string]int{}
	out := []T{}
	for len(out) < size {
		best, found := "", false
		for _, k := range keys {
			if taken[k] < len(parts[k]) && (!found || before(parts[k][taken[k]], parts[best][taken[best]]) < 0) {
				best, found = k, true
			}
		}
		if !found {
			break
		}
		item := parts[best][taken[best]]
		taken[best]++
		out = append(out, item)
		c := cursor(item)
		at[best] = [2]string{c.Key, c.ID}
	}
	for _, k := range keys {
		if taken[k] < len(parts[k]) {
			held, _ := json.Marshal(at)
			token := listfilter.Cursor{Key: string(held), ID: placesID}.Token()
			return out, &token
		}
	}
	return out, nil
}
