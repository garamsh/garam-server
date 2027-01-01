package api

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// MoveReads answers the move of tasks who may read a page (garam-server
// ADR-0467 decision 17), each asked of the policy service as a call of
// theirs is. readers are whoever of an organization could.
func (s *Server) MoveReads(readers func(context.Context, grn.GRN) ([]document.ErrandReader, error)) document.MayRead {
	return func(ctx context.Context, of grn.GRN, page string, who []string) (map[string]bool, []string, error) {
		on := docOf(of, page)
		may := make(map[string]bool, len(who))
		var asked []string
		var questions []policydecision.Question
		for _, w := range who {
			may[w] = false
			q, ok, err := s.readerQuestion(ctx, w)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				asked, questions = append(asked, w), append(questions, q)
			}
		}
		if len(questions) > 0 {
			allowed, err := s.mayRead(ctx, questions, []grn.GRN{on})
			if err != nil {
				return nil, nil, err
			}
			for i, w := range asked {
				may[w] = allowed[i]
			}
		}
		for _, w := range who {
			if !may[w] {
				managers, err := s.managingPeople(ctx, of, on, readers)
				return may, managers, err
			}
		}
		return may, nil, nil
	}
}

// managingPeople is the people of of who manage the page on and may read it.
func (s *Server) managingPeople(
	ctx context.Context, of, on grn.GRN, readers func(context.Context, grn.GRN) ([]document.ErrandReader, error),
) ([]string, error) {
	all, err := readers(ctx, of)
	if err != nil {
		return nil, err
	}
	var people []policydecision.Question
	for _, r := range all {
		if g, err := grn.Parse(r.ID); err == nil && g.ServiceType == user.ServiceType {
			people = append(people, policydecision.Question{Subject: g})
		}
	}
	reads, err := s.mayRead(ctx, people, []grn.GRN{on})
	if err != nil {
		return nil, err
	}
	var out []string
	for i, q := range people {
		if !reads[i] {
			continue
		}
		q.Action, q.Resource, q.Probe = org.ActionDocumentManage, on, true
		decision, err := s.decisions.Evaluations(ctx, []policydecision.Question{q})
		if err != nil {
			return nil, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
		}
		if decision[0].Allowed {
			out = append(out, q.Subject.String())
		}
	}
	return out, nil
}
