// Package letter reads an email as it came: its parts within the bounds
// of ADR-0476 decision 8, and whether its sender is known.
package letter

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"regexp"
	"slices"
	"strings"

	"github.com/emersion/go-message"
	"github.com/emersion/go-message/charset"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"
	"github.com/garamsh/garam/lib/errorx"
)

// The bounds an email is read within. One past any of them is kept as
// far as it was read, and says so.
const (
	MaxParts   = 100
	MaxLevels  = 10
	MaxText    = 1 << 20
	MaxHeaders = 256 << 10
	// maxHTML bounds what text is made of.
	maxHTML = 4 * MaxText
)

// Address is one address of a header field, with the name beside it.
type Address struct{ Name, Address string }

// Attachment is a part that is not the text of the email.
type Attachment struct {
	Name, Type string
	Content    []byte
}

// Letter is what was read of an email. Everything in it is its sender's
// claim.
type Letter struct {
	From, To, Cc, ReplyTo []Address
	Subject, MessageID    string
	InReplyTo, References []string
	Text                  string
	Attachments           []Attachment
	// Automatic marks an email that says it is automatic, of a list or a
	// return notice. Nothing answers it.
	Automatic bool
	// Cut says that the email was past a bound or could not be read to
	// its end.
	Cut bool

	// fields counts the header fields a signature has to cover, by name.
	fields map[string]int
}

// ErrUnreadable says that the bytes are not an email.
var ErrUnreadable = errorx.New(errorx.KindInvalidArgument, "not a readable email")

// covered are the header fields that are kept with whether a signature
// covers them (ADR-0476 decision 9).
var covered = []string{"from", "references", "in-reply-to", "to", "cc", "reply-to"}

var messageID = regexp.MustCompile(`<([^<>\s]+)>`)

// Read reads an email.
func Read(raw []byte) (Letter, error) {
	var out Letter
	head, body := split(raw)
	if len(head) > MaxHeaders {
		head, out.Cut = wholeFields(head[:MaxHeaders]), true
	}
	h, err := textproto.ReadHeader(bufio.NewReader(bytes.NewReader(append(slices.Clip(head), "\r\n\r\n"...))))
	if err != nil || h.Len() == 0 {
		return Letter{}, ErrUnreadable
	}
	out.fields = map[string]int{}
	for _, name := range covered {
		out.fields[name] = h.FieldsByKey(name).Len()
	}
	header := message.Header{Header: h}
	out.From = addresses(header, "From")
	out.To = addresses(header, "To")
	out.Cc = addresses(header, "Cc")
	out.ReplyTo = addresses(header, "Reply-To")
	out.Subject = text(header, "Subject")
	if ids := ids(header.Get("Message-Id")); len(ids) > 0 {
		out.MessageID = ids[0]
	}
	out.InReplyTo = ids(header.Get("In-Reply-To"))
	out.References = ids(header.Get("References"))
	out.Automatic = automatic(header)

	w := walker{out: &out, headers: len(head)}
	w.part(header, bytes.NewReader(body), 1)
	out.Text = clean(w.plain.String())
	if out.Text == "" {
		out.Text = clean(fromHTML(w.html.Bytes()))
	}
	if len(out.Text) > MaxText {
		out.Text, out.Cut = strings.ToValidUTF8(out.Text[:MaxText], ""), true
	}
	return out, nil
}

// split answers the header block and what follows the blank line.
func split(raw []byte) (head, body []byte) {
	for i := 0; i < len(raw); {
		end := bytes.IndexByte(raw[i:], '\n')
		if end < 0 {
			break
		}
		if line := raw[i : i+end]; len(line) == 0 || string(line) == "\r" {
			return bytes.TrimRight(raw[:i], "\r\n"), raw[i+end+1:]
		}
		i += end + 1
	}
	return bytes.TrimRight(raw, "\r\n"), nil
}

// wholeFields drops the field that head breaks off in.
func wholeFields(head []byte) []byte {
	for i := len(head) - 1; i > 0; i-- {
		if head[i-1] == '\n' && head[i] != ' ' && head[i] != '\t' {
			return bytes.TrimRight(head[:i], "\r\n")
		}
	}
	return nil
}

type walker struct {
	out     *Letter
	parts   int
	headers int
	plain   strings.Builder
	html    bytes.Buffer
}

// part reads one part, and answers false once a bound ends the reading.
func (w *walker) part(header message.Header, body io.Reader, level int) bool {
	if w.parts++; w.parts > MaxParts {
		w.out.Cut = true
		return false
	}
	kind, params, err := header.ContentType()
	if err != nil || kind == "" {
		kind = "text/plain"
	}
	kind = strings.ToLower(kind)
	if strings.HasPrefix(kind, "multipart/") && params["boundary"] != "" {
		if kind == "multipart/report" {
			w.out.Automatic = true
		}
		if level >= MaxLevels {
			w.out.Cut = true
			return true
		}
		parts := textproto.NewMultipartReader(body, params["boundary"])
		for {
			p, err := parts.NextPart()
			if err == io.EOF {
				return true
			}
			if err != nil {
				w.out.Cut = true
				return true
			}
			for f := p.Header.Fields(); f.Next(); {
				w.headers += len(f.Key()) + len(f.Value())
			}
			if w.headers > MaxHeaders {
				w.out.Cut = true
				return false
			}
			if !w.part(message.Header{Header: p.Header}, p, level+1) {
				return false
			}
		}
	}
	w.leaf(header, kind, params, body)
	return true
}

func (w *walker) leaf(header message.Header, kind string, params map[string]string, body io.Reader) {
	switch strings.ToLower(strings.TrimSpace(header.Get("Content-Transfer-Encoding"))) {
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	}
	disposition, about, _ := header.ContentDisposition()
	name := about["filename"]
	if name == "" {
		name = params["name"]
	}
	isText := (kind == "text/plain" || kind == "text/html") && !strings.EqualFold(disposition, "attachment") && name == ""
	if isText {
		// A charset nobody knows is read as it stands.
		if label := params["charset"]; label != "" {
			if decoded, err := charset.Reader(label, body); err == nil {
				body = decoded
			}
		}
	}
	content, err := io.ReadAll(body)
	if err != nil {
		w.out.Cut = true
	}
	switch {
	case !isText:
		if name = clean(name); name == "" {
			name = "attachment"
		}
		w.out.Attachments = append(w.out.Attachments, Attachment{Name: name, Type: clean(kind), Content: content})
	case kind == "text/plain":
		if w.plain.Len() > 0 {
			w.plain.WriteByte('\n')
		}
		w.plain.Write(content[:min(len(content), MaxText+1)])
	default:
		room := maxHTML - w.html.Len()
		if len(content) > room {
			content, w.out.Cut = content[:room], true
		}
		w.html.Write(content)
	}
}

// clean is s as text that can be kept.
func clean(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", ""))
}

func text(h message.Header, key string) string {
	s, err := h.Text(key)
	if err != nil {
		s = h.Get(key)
	}
	return clean(s)
}

// addresses reads every field of the name. One that does not parse adds
// nothing.
func addresses(h message.Header, key string) []Address {
	var out []Address
	for f := h.FieldsByKey(key); f.Next(); {
		one := mail.Header{}
		one.Set(key, f.Value())
		list, err := one.AddressList(key)
		if err != nil {
			continue
		}
		for _, a := range list {
			out = append(out, Address{Name: clean(a.Name), Address: clean(a.Address)})
		}
	}
	return out
}

func ids(field string) []string {
	var out []string
	for _, m := range messageID.FindAllStringSubmatch(field, -1) {
		out = append(out, clean(m[1]))
	}
	return out
}

func automatic(h message.Header) bool {
	if v := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted"))); v != "" && v != "no" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Precedence"))) {
	case "bulk", "list", "junk", "auto_reply":
		return true
	}
	return h.Has("List-Id") || h.Has("List-Post") || h.Has("List-Unsubscribe") ||
		strings.TrimSpace(h.Get("Return-Path")) == "<>"
}
