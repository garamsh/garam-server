package grpc

import (
	"regexp"
	"slices"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// DocumentRuleKind is which sharing setting a DocumentRule is.
type DocumentRuleKind string

const (
	// RulePageShare is a share of one page alone.
	RulePageShare DocumentRuleKind = "page-share"
	// RuleListedOnly is a page shared only to those listed.
	RuleListedOnly DocumentRuleKind = "listed-only"
	// RuleBotHome is a bot's home.
	RuleBotHome DocumentRuleKind = "bot-home"
)

// DocumentRule is what one sharing setting's policy says, for a policy
// that choices cannot say.
type DocumentRule struct {
	Kind DocumentRuleKind
	// Principals are those a page share permits and those a bot's home
	// does not forbid.
	Principals []string
	// Actions are the actions permitted or forbidden.
	Actions []cowork.Action
}

var (
	pageShareHead = regexp.MustCompile(`^permit \(principal (?:==|in) Iam::(?:User|Bot|Team)::"([^"\\]+)",`)
	homeExcept    = regexp.MustCompile(`unless \{ principal == Iam::Bot::"([^"\\]+)"(?: \|\| principal == Iam::User::"([^"\\]+)")? \};$`)
)

// ReadDocumentRule reads the policy of a sharing setting back, by the
// name it is stored under, the page its head names and its text. It
// answers only where writing that setting again gives that same text, so
// that a text written otherwise is never said to be one.
func ReadDocumentRule(name, resource, text string) (DocumentRule, bool) {
	doc, err := grn.Parse(resource)
	if err != nil {
		return DocumentRule{}, false
	}
	switch name {
	case "document listed only":
		if text != listedForbid(doc, resource) {
			return DocumentRule{}, false
		}
		return DocumentRule{Kind: RuleListedOnly, Actions: cowork.RoleManage.Actions()}, true
	case "document bot home":
		found := homeExcept.FindStringSubmatch(text)
		if found == nil || text != homeForbid(resource, found[1], found[2]) {
			return DocumentRule{}, false
		}
		principals := slices.DeleteFunc(found[1:], func(one string) bool { return one == "" })
		return DocumentRule{Kind: RuleBotHome, Principals: principals, Actions: cowork.RoleManage.Actions()}, true
	}
	role, ok := strings.CutPrefix(name, "document "+policyfeed.DocumentPage+" ")
	if !ok || !slices.Contains(pageRoles, cowork.Role(role)) {
		return DocumentRule{}, false
	}
	found := pageShareHead.FindStringSubmatch(text)
	if found == nil {
		return DocumentRule{}, false
	}
	written, err := sharePermit(policyfeed.DocumentPage, found[1], resource, cowork.Role(role))
	if err != nil || text != written {
		return DocumentRule{}, false
	}
	return DocumentRule{Kind: RulePageShare, Principals: found[1:2], Actions: cowork.Role(role).Actions()}, true
}
