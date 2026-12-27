// Package photo is a person's photo (ADR-0457): the picture they set, who
// may read it, and the clearing of the ones that are nobody's any more.
package photo

import (
	"github.com/garamsh/garam/lib/errorx"
)

const (
	// MaxUploadBytes is the most bytes of a picture taken.
	MaxUploadBytes = 2 << 20
	// MaxUploadSide is the most pixels a side of it has.
	MaxUploadSide = 2048
	// Side is the pixels a side of the photo kept.
	Side = 512
	// ContentType is what every photo kept is.
	ContentType = "image/jpeg"
)

var (
	// ErrNotFound is returned for a photo that is not there or is not
	// the caller's to read, which the two are not told apart.
	ErrNotFound = errorx.New(errorx.KindNotFound, "photo not found")
	// ErrTooLarge is returned for a picture past MaxUploadBytes or
	// MaxUploadSide.
	ErrTooLarge = errorx.New(errorx.KindInvalidArgument, "a photo is at most 2 MiB and 2048 pixels a side")
	// ErrType is returned for bytes that are no JPEG, PNG or WebP.
	ErrType = errorx.New(errorx.KindInvalidArgument, "a photo is a JPEG, PNG or WebP picture")
	// ErrNotSquare is returned for a picture whose sides differ.
	ErrNotSquare = errorx.New(errorx.KindInvalidArgument, "a photo is square")
	// ErrUnreadable is returned for a picture that does not decode.
	ErrUnreadable = errorx.New(errorx.KindInvalidArgument, "the picture could not be read")
	// ErrUnavailable is returned where the deployment names no store.
	ErrUnavailable = errorx.New(errorx.KindUnavailable, "photos are not kept here")
)
