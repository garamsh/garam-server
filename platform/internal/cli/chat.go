package cli

import (
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"

	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/chatweb"
	"github.com/garamsh/garam/lib/errorx"
)

const serviceChat = "garam-chat"

// newChatCommand constructs `garam chat`, the server of the chat's
// origin (ADR-0460). It opens no database.
func newChatCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "chat",
		Short: "Serve the chat's origin",
		Args:  cobra.NoArgs,
		RunE:  runChat,
	}
}

func runChat(cmd *cobra.Command, _ []string) error {
	ctx, stop := serveSignalContext(cmd.Context())
	defer stop()

	obs, err := newObservability(ctx, serviceChat)
	if err != nil {
		return err
	}
	defer obs.close(ctx)

	cfg, closeFiles, err := chatConfig()
	if err != nil {
		return err
	}
	defer closeFiles()
	// The line names the route and never the address, whose query holds
	// a code or a sign-out's value.
	cfg.Wrap = obs.logRequests
	handler, err := chatweb.New(cfg)
	if err != nil {
		return err
	}
	stopOps, err := obs.listenOps(envOr(envMetricsAddr, defaultMetricsAddr), obs.apiOpsHandler())
	if err != nil {
		return err
	}
	defer stopOps()
	addr := envOr(envHTTPAddr, ":8080")
	srv := &http.Server{Addr: addr, Handler: obs.recoverPanics(handler), ReadTimeout: requestReadTimeout}
	obs.logger.Info("serving chat", slog.String("addr", addr))
	return obs.serveHTTP(ctx, shutdownGrace, srv, srv.ListenAndServe)
}

// chatConfig reads what the chat server is given, and answers the
// close of the files it opened.
func chatConfig() (chatweb.Config, func(), error) {
	cfg := chatweb.Config{ClientID: envOr(envChatClientID, "chat")}
	for name, into := range map[envName]**url.URL{
		envChatOrigin: &cfg.Origin, envChatAPIURL: &cfg.API, envChatSignInURL: &cfg.SignInURL,
	} {
		u, err := url.Parse(envOr(name, ""))
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
			return cfg, nil, errorx.New(errorx.KindInvalidArgument, string(name)+" is an http or https URL")
		}
		*into = u
	}
	root, err := os.OpenRoot(envOr(envChatFiles, ""))
	if err != nil {
		return cfg, nil, errorx.Wrap(err, string(envChatFiles), errorx.KindInvalidArgument)
	}
	files := root.FS()
	if _, err := fs.Stat(files, "index.html"); err != nil {
		_ = root.Close()
		return cfg, nil, errorx.Wrap(err, string(envChatFiles)+" holds no index.html", errorx.KindInvalidArgument)
	}
	cfg.Files = files
	return cfg, func() { _ = root.Close() }, nil
}
