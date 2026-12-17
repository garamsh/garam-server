package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
)

// newPolicyFeedCommand constructs `garam policy-feed start|ensure|stop|
// status`: how a deployment turns on the feed of the policy service,
// makes sure it is on, turns it off and reads where it stands
// (ADR-0140 §10, ADR-0240). They are siblings of `serve`, so no
// serving process switches the feed.
func newPolicyFeedCommand() *cobra.Command {
	feed := &cobra.Command{
		Use:   "policy-feed",
		Short: "Turn the feed of the policy service on or off",
	}
	feed.AddCommand(
		&cobra.Command{
			Use:   "start",
			Short: "Enable the feed and mark every live entity",
			Long: "Enable the feed and mark every live entity.\n\n" +
				"It locks the source tables against writes while it runs, " +
				"so run it at low traffic. A write that Postgres aborts " +
				"for a deadlock with it is rolled back whole; repeat that " +
				"write, or run the command again if it was the one aborted.",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return switchFeed(cmd, func(s policyfeed.Switch) (string, error) {
					marked, err := s.Start(cmd.Context())
					return fmt.Sprintf("policy feed started: %d entities marked", marked), err
				})
			},
		},
		&cobra.Command{
			Use:   "ensure",
			Short: "Start the feed when it is off, and touch nothing when it is on",
			Long: "Start the feed when it is off, and touch nothing when it is on.\n\n" +
				"The chart runs it after every install and upgrade, so a database " +
				"restored with the feed off comes back with it on. Unlike start " +
				"it takes no lock and marks nothing while the feed is on, so it " +
				"is safe to run at any time and as often as asked.",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return switchFeed(cmd, func(s policyfeed.Switch) (string, error) {
					return ensureFeed(cmd.Context(), s)
				})
			},
		},
		&cobra.Command{
			Use:   "status",
			Short: "Print whether the feed is on and what its outbox holds",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return switchFeed(cmd, func(s policyfeed.Switch) (string, error) {
					return feedStatus(cmd.Context(), s)
				})
			},
		},
		&cobra.Command{
			Use:   "stop",
			Short: "Disable the feed and empty the outbox",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return switchFeed(cmd, func(s policyfeed.Switch) (string, error) {
					removed, err := s.Stop(cmd.Context())
					return fmt.Sprintf("policy feed stopped: %d marks removed", removed), err
				})
			},
		},
	)
	return feed
}

// ensureFeed starts the feed unless it is on.
func ensureFeed(ctx context.Context, s policyfeed.Switch) (string, error) {
	enabled, err := s.Enabled(ctx)
	if err != nil {
		return "", err
	}
	if enabled {
		return "policy feed already on", nil
	}
	marked, err := s.Start(ctx)
	return fmt.Sprintf("policy feed started: %d entities marked", marked), err
}

// feedStatus is the line `policy-feed status` prints.
func feedStatus(ctx context.Context, s policyfeed.Switch) (string, error) {
	enabled, err := s.Enabled(ctx)
	if err != nil {
		return "", err
	}
	standing, err := s.Outbox(ctx)
	if err != nil {
		return "", err
	}
	state := "off"
	if enabled {
		state = "on"
	}
	return fmt.Sprintf("policy feed: %s\noutbox: %d pending, %d set aside", state, standing.Pending, standing.SetAside), nil
}

func switchFeed(cmd *cobra.Command, do func(policyfeed.Switch) (string, error)) error {
	pool, err := openPool(cmd.Context())
	if err != nil {
		return err
	}
	defer pool.Close()
	line, err := do(policyfeedpg.New(pool))
	if err != nil {
		return err
	}
	cmd.Println(line)
	return nil
}
