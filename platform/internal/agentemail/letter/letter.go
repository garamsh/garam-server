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
	"unicode"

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

	// fields counts the fields of the whole header by name, in lower
	// case, whatever was cut or skipped of it.
	fields map[string]int
	// partial says that the header was not read whole.
	partial bool
}

// ErrUnreadable says that the bytes are not an email.
var ErrUnreadable = errorx.New(errorx.KindInvalidArgument, "not a readable email")

// covered are the header fields that are kept with whether a signature
// covers them (ADR-0476 decision 9).
var covered = []string{"from", "subject", "references", "in-reply-to", "to", "cc", "reply-to"}

// once are the fields garam reads or shows. A mail program reads the top
// one of a name and a signature check the lowest, so an email with two of
// any is from nobody.
var once = []string{"from", "subject", "message-id", "date", "content-type", "content-transfer-encoding",
	"mime-version", "to", "cc", "reply-to", "in-reply-to", "references"}

var messageID = regexp.MustCompile(`<([^<>\s]+)>`)

// Read reads an email.
func Read(raw []byte) (Letter, error) {
	var out Letter
	head, body := split(raw)
	out.fields = count(head)
	if len(head) > MaxHeaders {
		head, out.partial = wholeFields(head[:MaxHeaders]), true
	}
	head, skipped := sound(head)
	out.partial = out.partial || skipped
	out.Cut = out.partial
	h, err := textproto.ReadHeader(bufio.NewReader(bytes.NewReader(append(slices.Clip(head), "\r\n\r\n"...))))
	if err != nil || h.Len() == 0 {
		return Letter{}, ErrUnreadable
	}
	header := message.Header{Header: h}
	out.From = addresses(header, "From")
	out.To = addresses(header, "To")
	out.Cc = addresses(header, "Cc")
	out.ReplyTo = addresses(header, "Reply-To")
	out.Subject = line(text(header, "Subject"))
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

// count answers how many fields of each name a header block has.
func count(head []byte) map[string]int {
	out := map[string]int{}
	for one := range bytes.SplitSeq(head, []byte("\n")) {
		if len(one) == 0 || one[0] == ' ' || one[0] == '\t' {
			continue
		}
		if name, _, found := bytes.Cut(one, []byte(":")); found {
			out[strings.ToLower(string(bytes.TrimSpace(name)))]++
		}
	}
	return out
}

// sound drops the fields of a header block that no header can hold, so
// that one bad line does not cost the email, and says whether it did.
func sound(head []byte) (out []byte, skipped bool) {
	keeping := false
	for _, one := range bytes.SplitAfter(head, []byte("\n")) {
		if len(one) == 0 {
			continue
		}
		if one[0] != ' ' && one[0] != '\t' {
			name, _, found := bytes.Cut(one, []byte(":"))
			keeping = found && fieldName(bytes.TrimRight(name, " \t"))
		}
		if !keeping {
			skipped = true
			continue
		}
		out = append(out, one...)
	}
	return bytes.TrimRight(out, "\r\n"), skipped
}

// fieldName says whether name is printable ASCII with no space.
func fieldName(name []byte) bool {
	return len(name) > 0 && !slices.ContainsFunc(name, func(c byte) bool { return c <= ' ' || c > '~' })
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
	// A text is read no further than it can be kept.
	if isText {
		bound := int64(MaxText + 1)
		if kind == "text/html" {
			bound = maxHTML + 1
		}
		body = io.LimitReader(body, bound)
	}
	content, err := io.ReadAll(body)
	if err != nil {
		w.out.Cut = true
	}
	switch {
	case !isText:
		if name = line(name); name == "" {
			name = "attachment"
		}
		w.out.Attachments = append(w.out.Attachments, Attachment{Name: name, Type: line(kind), Content: content})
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

// line is s as one line that is shown as it is written: a control
// character is a space, and what turns the direction of writing is left
// out.
func line(s string) string {
	return clean(strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		case unicode.IsControl(r) || r == '\u2028' || r == '\u2029':
			return ' '
		}
		return r
	}, s))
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
			out = append(out, Address{Name: line(a.Name), Address: line(a.Address)})
		}
	}
	return out
}

func ids(field string) []string {
	var out []string
	for _, m := range messageID.FindAllStringSubmatch(field, -1) {
		out = append(out, line(m[1]))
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
