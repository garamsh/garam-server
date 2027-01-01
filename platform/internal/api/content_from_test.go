package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

const mailLine = "Content from Mail (https://mail.example)"

// writtenCowork keeps the words its last write was given.
type writtenCowork struct {
	*runCowork
	wrote *[]string
}

func (s writtenCowork) keep(words *string) {
	if words != nil {
		*s.wrote = append(*s.wrote, *words)
	}
}

func (s writtenCowork) CreateNode(ctx context.Context, org grn.GRN, author string, d document.NodeDraft) (document.Node, error) {
	s.keep(d.Body)
	return s.runCowork.CreateNode(ctx, org, author, d)
}

func (s writtenCowork) Remember(ctx context.Context, org, bot grn.GRN, d document.NodeDraft) (document.Node, error) {
	s.keep(d.Body)
	return s.runCowork.Remember(ctx, org, bot, d)
}

func (s writtenCowork) MakeTask(ctx context.Context, org grn.GRN, author string, d document.TaskDraft) (document.Node, error) {
	s.keep(d.Page.Body)
	return s.runCowork.MakeTask(ctx, org, author, d)
}

func (s writtenCowork) ChangeNode(ctx context.Context, org grn.GRN, editor, id string, c document.NodeChange) (document.Node, error) {
	s.keep(c.Body)
	return s.runCowork.ChangeNode(ctx, org, editor, id, c)
}

func (s writtenCowork) ChangeLegacy(ctx context.Context, org grn.GRN, editor, id string, c document.LegacyChange) (document.Node, error) {
	s.keep(c.Body)
	return s.runCowork.ChangeLegacy(ctx, org, editor, id, c)
}

func (s writtenCowork) ChangeMemory(_ context.Context, _, _ grn.GRN, id string, c document.NodeChange) (document.Node, error) {
	s.keep(c.Body)
	return s.nodes[id], nil
}

func (s writtenCowork) EditBlocks(ctx context.Context, org grn.GRN, id, editor, reach string, bot bool,
	e []document.PageEdit) ([]document.EditAnswer, time.Duration, error) {
	for _, edit := range e {
		*s.wrote = append(*s.wrote, strings.Join(edit.Named, "\n"))
	}
	return s.runCowork.EditBlocks(ctx, org, id, editor, reach, bot, e)
}

func (s writtenCowork) Comment(ctx context.Context, on document.CommentsOn, who string, d document.CommentDraft,
	t document.CommentTelling) (document.Comment, error) {
	s.keep(&d.Body)
	return s.runCowork.Comment(ctx, on, who, d, t)
}

func (s writtenCowork) ChangeComment(ctx context.Context, on document.CommentsOn, who, id string, c document.CommentChange,
	t document.CommentTelling) (document.Comment, error) {
	s.keep(c.Body)
	return s.runCowork.ChangeComment(ctx, on, who, id, c, t)
}

// writtenTasks keeps the words a task's write was given. It holds no task.
type writtenTasks struct {
	madeTasks
	wrote *[]string
}

func (s writtenTasks) Make(_ context.Context, _ grn.GRN, _ task.Actor, d task.Draft) (task.State, error) {
	*s.wrote = append(*s.wrote, d.Text)
	return task.State{}, task.ErrNotFound
}

func (s writtenTasks) Read(context.Context, grn.GRN, string, string) (task.State, error) {
	return task.State{}, nil
}

func (s writtenTasks) Edit(_ context.Context, _ grn.GRN, _ task.Actor, _ string, e task.Edit) (task.State, error) {
	if e.Text != nil {
		*s.wrote = append(*s.wrote, *e.Text)
	}
	return task.State{}, task.ErrNotFound
}

func (s writtenTasks) Comment(_ context.Context, _ grn.GRN, _ task.Actor, _, _, body string) (task.Comment, error) {
	*s.wrote = append(*s.wrote, body)
	return task.Comment{}, task.ErrNotFound
}

func (s writtenTasks) ChangeComment(_ context.Context, _ grn.GRN, _ task.Actor, _, _, body string) (task.Comment, error) {
	*s.wrote = append(*s.wrote, body)
	return task.Comment{}, task.ErrNotFound
}

// TestContentFrom_WhatARunWritesHoldsTheLineOfWhatItRead makes every
// write of words a run has, by a run that read a service asking to be
// named, by one that read none, and changes that write no words.
func TestContentFrom_WhatARunWritesHoldsTheLineOfWhatItRead(t *testing.T) {
	d := newRunReading(t)
	wrote := &[]string{}
	connections := newMemConnections()
	d.f.server.
		WithConnections(connection.NewService(connections, connection.Config{Providers: connection.Providers{
			List: []connection.Provider{{ID: "mail", Attribution: &connection.Attribution{
				Name: "Mail", URL: "https://mail.example", Mark: "mail"}}}}})).
		WithCowork(writtenCowork{d.store, wrote}).
		WithTasks(&writtenTasks{wrote: wrote})
	page := "/cowork/pages/" + cleanPage
	comments := "/cowork/nodes/" + cleanPage + "/comments"
	memory, memoryPages := "/cowork/memory/"+d.slug, "/cowork/memory-pages/"+d.slug
	one := "/tasks/" + uuid.NewString()
	writes := []struct{ name, method, path, body string }{
		{"a page", http.MethodPost, "/cowork/pages", `{"title":"Sent","body":"Sent"}`},
		{"a node", http.MethodPost, "/cowork/nodes", `{"name":"Sent","type":"page","body":"Sent"}`},
		{"a task page", http.MethodPost, "/cowork/tasks", `{"title":"Sent","body":"Sent"}`},
		{"a page changed", http.MethodPatch, page, `{"version":1,"body":"Sent"}`},
		{"a node changed", http.MethodPatch, "/cowork/nodes/" + cleanPage, `{"version":1,"body":"Sent"}`},
		{"a page edited", http.MethodPost, page + "/edits", editBody},
		{"a comment", http.MethodPost, comments, `{"body":"Sent"}`},
		{"a comment changed", http.MethodPatch, comments + "/c2", `{"body":"Sent"}`},
		{"a memory page", http.MethodPost, memoryPages, `{"title":"Sent","body":"Sent"}`},
		{"a memory", http.MethodPost, memory, `{"name":"Sent","type":"page","body":"Sent"}`},
		{"a memory page changed", http.MethodPatch, memoryPages + "/" + cleanMemo, `{"version":1,"body":"Sent"}`},
		{"a memory changed", http.MethodPatch, memory + "/" + cleanMemo, `{"version":1,"body":"Sent"}`},
		{"a task", http.MethodPost, "/tasks", `{"id":"` + uuid.NewString() + `","title":"Sent","text":"Sent"}`},
		{"a task changed", http.MethodPatch, one, `{"version":1,"text":"Sent"}`},
		{"a task comment", http.MethodPost, one + "/comments", `{"id":"` + uuid.NewString() + `","body":"Sent"}`},
		{"a task comment changed", http.MethodPatch, one + "/comments/" + uuid.NewString(), `{"body":"Sent"}`},
	}
	for _, read := range []bool{true, false} {
		connections.read = nil
		if read {
			connections.read = []connection.Read{{Connection: "post", Provider: "mail"}}
		}
		for _, w := range writes {
			*wrote, connections.askedOf = nil, nil
			rec := d.as(t, byPerson, w.method, w.path, w.body)
			require.Len(t, *wrote, 1, "%s: %d %s", w.name, rec.Code, rec.Body.String())
			if read {
				assert.Contains(t, (*wrote)[0], mailLine, w.name)
			} else {
				assert.NotContains(t, (*wrote)[0], mailLine, w.name)
			}
			assert.Len(t, connections.askedOf, 1, "%s asks of its run", w.name)
		}
	}

	connections.read = []connection.Read{{Connection: "post", Provider: "mail"}}
	for _, w := range []struct{ name, path, body string }{
		{"a title", page, `{"version":1,"title":"Sent"}`},
		{"a task's title", one, `{"version":1,"title":"Sent"}`},
	} {
		*wrote = nil
		d.as(t, byPerson, http.MethodPatch, w.path, w.body)
		for _, words := range *wrote {
			assert.NotContains(t, words, mailLine, w.name)
		}
	}

	// A person's own writing is of no run.
	*wrote = nil
	rec := d.f.do(t, http.MethodPatch, d.f.path(page), `{"version":1,"body":"mine"}`, d.f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"mine"}, *wrote)
}
