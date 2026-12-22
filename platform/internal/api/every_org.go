package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"runtime/debug"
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
	// aloneReadTime is what the one organization `org` names has, since
	// nothing else waits on it.
	aloneReadTime = 10 * time.Second
	// listTime is what a list of every organization has as a whole.
	listTime = 5 * time.Second
	// orgsAtOnce is how many organizations of one request are read side
	// by side.
	orgsAtOnce = 8
)

// noOrg is the part of a list that is of no organization the caller is
// an active member of.
const noOrg = ""

type ownOrg struct {
	grn  grn.GRN
	name string
}

// listOf answers r held to the time a whole list has, and the
// organizations it is read from. The caller cancels.
func (s *Server) listOf(r *http.Request, who grn.GRN, only *string) (*http.Request, context.CancelFunc, []ownOrg, error) {
	within := listTime
	if only != nil {
		within = aloneReadTime
	}
	ctx, cancel := context.WithTimeout(r.Context(), within)
	r = r.WithContext(ctx)
	orgs, err := s.ownOrgs(ctx, who, only)
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	return r, cancel, orgs, nil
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

// readParts is what a list of every organization read.
type readParts[T any] struct {
	// values holds what was read, by the organization's GRN, and the
	// part of no organization under noOrg.
	values map[string]T
	orgs   *apigen.OrgReads
	// outside is how the part of no organization went, nil where none
	// was asked for.
	outside *apigen.OrgReadState
}

// eachOrg reads each of orgs by itself, several at a time and each
// within its own time, and with them rest, the part of the list that is
// of no organization, where the list has one. One that fails is left
// out; the whole fails where no organization was read, or, with none to
// read, where rest was not.
func eachOrg[T any](s *Server, r *http.Request, orgs []ownOrg, only bool,
	read func(*http.Request, ownOrg) (T, error), rest func(*http.Request) (T, error),
) (readParts[T], error) {
	within := orgReadTime
	if only {
		within = aloneReadTime
	}
	if s.orgReadWithin != 0 {
		within = s.orgReadWithin
	}
	type job struct {
		read  func(*http.Request) (T, error)
		of    slog.Attr
		value T
		state apigen.OrgReadState
		err   error
	}
	jobs := make([]*job, 0, len(orgs)+1)
	for _, o := range orgs {
		jobs = append(jobs, &job{of: slog.String("org", o.grn.String()), read: func(r *http.Request) (T, error) { return read(r, o) }})
	}
	if rest != nil {
		jobs = append(jobs, &job{of: slog.String("org", "none"), read: rest})
	}
	free := make(chan struct{}, orgsAtOnce)
	var wg sync.WaitGroup
	for _, j := range jobs {
		free <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-free }()
			j.value, j.state, j.err = readListPart(s, r, within, j.read)
			if j.err != nil {
				slog.WarnContext(r.Context(), "a part is left out of a list",
					j.of, slog.String("state", string(j.state)), slog.String("error", j.err.Error()))
			}
		}()
	}
	wg.Wait()

	states := make(apigen.OrgReads, len(orgs))
	out := readParts[T]{values: make(map[string]T, len(jobs)), orgs: &states}
	for i, o := range orgs {
		j := jobs[i]
		states[i] = apigen.OrgRead{Org: o.grn.Identifier, Name: o.name, State: j.state}
		if j.err == nil {
			out.values[o.grn.String()] = j.value
		}
	}
	if len(orgs) > 0 && len(out.values) == 0 {
		return out, errorx.Wrap(jobs[0].err, "no organization was read", errorx.KindUnavailable)
	}
	if rest != nil {
		j := jobs[len(orgs)]
		out.outside = &j.state
		if j.err == nil {
			out.values[noOrg] = j.value
		} else if len(orgs) == 0 {
			return out, errorx.Wrap(j.err, "nothing was read", errorx.KindUnavailable)
		}
	}
	return out, nil
}

// readListPart reads one part of a list in one of the process's turns, so
// that lists leave the database pool connections for everything else.
// Its own time starts once it has a turn; the wait counts against the
// list's. A panic is that part's failure: this runs outside the
// goroutine RecoverPanics covers, where one would end the process.
func readListPart[T any](s *Server, r *http.Request, within time.Duration, read func(*http.Request) (T, error)) (value T, state apigen.OrgReadState, err error) {
	select {
	case s.orgReads <- struct{}{}:
		defer func() { <-s.orgReads }()
	case <-r.Context().Done():
		return value, apigen.OrgReadSlow, r.Context().Err()
	}
	ctx, cancel := context.WithTimeout(r.Context(), within)
	defer cancel()
	defer func() {
		if v := recover(); v != nil {
			state = apigen.OrgReadUnavailable
			err = errorx.New(errorx.KindInternal, fmt.Sprintf("panic: %v\n%s", v, debug.Stack()))
		}
	}()
	if value, err = read(r.WithContext(ctx)); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return value, apigen.OrgReadSlow, err
		}
		return value, apigen.OrgReadUnavailable, err
	}
	return value, apigen.OrgReadDone, nil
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
