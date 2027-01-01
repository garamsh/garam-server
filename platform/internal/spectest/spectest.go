// Package spectest reads the operations a specification declares, so a
// test can call every one of them and a route added later is among
// them with nothing to edit.
package spectest

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// Operation is one operation of a specification, with a request that
// binds: Path holds a value for each parameter the path and the query
// require, and Header for each header.
type Operation struct {
	ID     string
	Method string
	// Route is the path as the document names it.
	Route  string
	Path   string
	Header http.Header
	// Open is an operation whose security is declared empty: it asks
	// nobody who calls.
	Open bool
}

// parameter is a parameter of an operation, or a reference to one.
type parameter struct {
	Ref      string `yaml:"$ref"`
	Name     string `yaml:"name"`
	In       string `yaml:"in"`
	Required bool   `yaml:"required"`
	Schema   schema `yaml:"schema"`
}

type schema struct {
	Ref    string   `yaml:"$ref"`
	Type   string   `yaml:"type"`
	Format string   `yaml:"format"`
	Enum   []string `yaml:"enum"`
}

type document struct {
	Paths      map[string]map[string]yaml.Node `yaml:"paths"`
	Components struct {
		Parameters map[string]parameter `yaml:"parameters"`
		Schemas    map[string]schema    `yaml:"schemas"`
	} `yaml:"components"`
}

// anID is the value of a parameter known names none for and whose type
// is a string of no declared form.
const anID = "0e5f6a10-0000-4000-8000-000000000001"

// Operations answers the operations of the OpenAPI document raw, in no
// order. known holds the value of a parameter by its name; any other
// required one is given a value of the type it declares.
func Operations(t testing.TB, raw []byte, known map[string]string) []Operation {
	t.Helper()
	var doc document
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	var out []Operation
	for path, item := range doc.Paths {
		var shared []parameter
		if node, ok := item["parameters"]; ok {
			require.NoError(t, node.Decode(&shared), path)
		}
		for name, node := range item {
			method := strings.ToUpper(name)
			if !slices.Contains(methods, method) {
				continue
			}
			var declared struct {
				ID         string            `yaml:"operationId"`
				Parameters []parameter       `yaml:"parameters"`
				Security   *[]map[string]any `yaml:"security"`
			}
			require.NoError(t, node.Decode(&declared), "%s %s", method, path)
			op := Operation{ID: declared.ID, Method: method, Route: path, Path: path, Header: http.Header{},
				Open: declared.Security != nil && len(*declared.Security) == 0}
			query := url.Values{}
			for _, p := range slices.Concat(shared, declared.Parameters) {
				if p.Ref != "" {
					p = doc.Components.Parameters[last(p.Ref)]
				}
				value := doc.value(p, known)
				switch {
				case p.In == "path":
					op.Path = strings.ReplaceAll(op.Path, "{"+p.Name+"}", url.PathEscape(value))
				case p.In == "query" && p.Required:
					query.Set(p.Name, value)
				case p.In == "header" && p.Required:
					op.Header.Set(p.Name, value)
				}
			}
			if len(query) > 0 {
				op.Path += "?" + query.Encode()
			}
			out = append(out, op)
		}
	}
	require.NotEmpty(t, out, "the document declares no operation")
	return out
}

func (d document) value(p parameter, known map[string]string) string {
	if value, ok := known[p.Name]; ok {
		return value
	}
	s := p.Schema
	if s.Ref != "" {
		s = d.Components.Schemas[last(s.Ref)]
	}
	switch {
	case len(s.Enum) > 0:
		return s.Enum[0]
	case s.Type == "integer":
		return "1"
	case s.Format == "date-time":
		return "2026-01-01T00:00:00Z"
	}
	return anID
}

// last is the name a reference ends in.
func last(ref string) string { return ref[strings.LastIndex(ref, "/")+1:] }
