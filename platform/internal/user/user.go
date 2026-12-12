// Package user owns the User aggregate.
//
// A User is identified by its GRN. Org membership is recorded in the
// org domain (Membership); the User aggregate does not duplicate it.
// A User holds no role of its own: what it may do is read from its
// membership, its groups and its projects (ADR-0162). Policies are
// stored but not yet evaluated: attaching a policy to a single subject
// is future work (ADR-0007).
package user

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ServiceType is the canonical GRN service-type for users.
const ServiceType = "user"

// ErrUserNotFound is returned when a user lookup misses.
var ErrUserNotFound = errorx.New(errorx.KindNotFound, "user not found")

// ErrUserReferenced is a delete another row refuses. The user is there
// and stays there, which is why this is not ErrUserNotFound: a caller
// told the row is referenced can remove what references it and ask
// again. It names no table and no constraint, which would put the
// schema in an answer a caller reads (#733).
var ErrUserReferenced = errorx.New(errorx.KindFailedPrecondition, "user is referenced by another record")

// User is a human account. Every field is one the store writes and
// reads back, and the aggregate holds no invariant over any of them,
// so they are exported and whatever restores a row does it from
// outside this package (ADR-0069).
type User struct {
	GRN       grn.GRN
	Nickname  string
	Policies  []string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// New constructs a User, stamping CreatedAt and UpdatedAt from one
// instant.
func New(g grn.GRN, nickname string) *User {
	now := time.Now().UTC()
	return &User{GRN: g, Nickname: nickname, CreatedAt: now, UpdatedAt: now}
}

// NicknameMaxLength is the most characters a nickname holds.
const NicknameMaxLength = 100

// ParseNickname reads a nickname a person typed: trimmed, at least one
// character, at most NicknameMaxLength characters, and text PostgreSQL
// stores, which is valid UTF-8 without NUL.
func ParseNickname(s string) (string, error) {
	n := strings.TrimSpace(s)
	switch {
	case !utf8.ValidString(n) || strings.ContainsRune(n, 0):
		return "", errorx.New(errorx.KindInvalidArgument, "a nickname must be UTF-8 text without NUL characters")
	case n == "":
		return "", errorx.New(errorx.KindInvalidArgument, "a nickname must not be empty")
	case utf8.RuneCountInString(n) > NicknameMaxLength:
		return "", errorx.New(errorx.KindInvalidArgument, "a nickname is at most 100 characters")
	}
	return n, nil
}
