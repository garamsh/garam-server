package api

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// asText is a page's body for a reader that draws nothing, an export or
// a bot, with each question it draws after its line as text (garam
// ADR-0377 decision 5).
func (s *Server) asText(ctx context.Context, org grn.GRN, page, body string) (string, error) {
	if !document.HasQuestions(body) {
		return body, nil
	}
	asked, err := s.cowork.Questions(ctx, org, page)
	if errors.Is(err, document.ErrUnknownNode) {
		// The bots' memory keeps no questions, whatever line was copied
		// into it.
		return body, nil
	}
	if err != nil {
		return "", err
	}
	var ids []string
	for _, q := range asked {
		if ids = append(ids, q.By); q.Answer != nil {
			ids = append(ids, q.Answer.By)
		}
	}
	names, err := s.cowork.Names(ctx, ids)
	if err != nil {
		return "", err
	}
	return document.WithQuestions(body, asked, names), nil
}

// asRead is a page's body as who reads it: a bot reads its questions as
// text, and a person's client draws them.
func (s *Server) asRead(ctx context.Context, who *user.User, org grn.GRN, page, body string) (string, error) {
	if who.Errand == nil && !isRegisteredBot(who) {
		return body, nil
	}
	return s.asText(ctx, org, page, body)
}

// asWritten is a body who writes: what a bot was shown of a question is
// not the page's.
func asWritten(who *user.User, body *string) *string {
	if body == nil || who.Errand == nil && !isRegisteredBot(who) {
		return body
	}
	own := document.WithoutQuestionText(*body)
	return &own
}
