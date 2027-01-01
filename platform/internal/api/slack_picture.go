package api

import (
	"context"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/botlook/picture"
)

// SlackPictureRoute is where Slack reads the picture of a bot's post, on the
// api's listener (ADR-0478 decision 11).
const SlackPictureRoute = "GET /slack/pictures/{picture}"

// SlackPictureLooks answers which look an address is of; a
// *slackapp.Channels is one.
type SlackPictureLooks interface {
	PictureAt(ctx context.Context, id []byte) (botlook.Look, bool, error)
}

// SlackPicture answers a bot's picture to whoever has its address, which
// says neither whose the bot is nor which. An address is of one picture for
// good, so it is kept by who reads it.
func SlackPicture(looks SlackPictureLooks) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := hex.DecodeString(r.PathValue("picture"))
		if err != nil || len(id) != 16 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		look, found, err := looks.PictureAt(r.Context(), id)
		var drawn []byte
		if err == nil && found {
			drawn, err = picture.Draw(look)
		}
		switch {
		case err != nil:
			slog.ErrorContext(r.Context(), "a bot's picture was not drawn", slog.String("error", err.Error()))
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case !found:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", strconv.Itoa(len(drawn)))
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(drawn)
	})
}
