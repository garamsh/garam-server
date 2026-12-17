package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// newBotUsageCommand constructs `garam bot-usage meter|unmeter
// <instance-grn>` and `garam bot-usage limit <org-slug> <hours>|clear`:
// how the deployment puts an instance on the default bot cluster, where
// its bot-hours are counted, and gives one organization a limit other
// than the default (ADR-0237). No route writes either, so an
// organization cannot raise its own limit.
func newBotUsageCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "bot-usage",
		Short: "Meter an instance of the default bot cluster and set an organization's own limit",
	}
	for _, act := range []struct {
		use, short, done string
		metered          bool
	}{
		{"meter", "Count the bot-hours of an instance on the default cluster", "metered", true},
		{"unmeter", "Stop counting the bot-hours of an instance", "no longer metered", false},
	} {
		cmd.AddCommand(&cobra.Command{
			Use:   act.use + " <instance-grn>",
			Short: act.short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				g, err := grn.Parse(args[0])
				if err != nil {
					return errorx.Wrap(err, "instance", errorx.KindInvalidArgument)
				}
				return withBotStore(cmd, func(s *botpg.Store) error {
					if err := s.SetMetered(cmd.Context(), g, act.metered); err != nil {
						return err
					}
					cmd.Println(g.String() + " " + act.done)
					return nil
				})
			},
		})
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "limit <org-slug> <hours|clear>",
		Short: "Give an organization its own monthly limit in bot-hours, or clear it to take the default again",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			org := grn.Org(args[0])
			return withBotStore(cmd, func(s *botpg.Store) error {
				if args[1] == "clear" {
					if err := s.ClearLimit(cmd.Context(), org); err != nil {
						return err
					}
					cmd.Println(args[0] + " takes the default limit")
					return nil
				}
				hours, err := strconv.Atoi(args[1])
				if err != nil || hours < 1 {
					return errorx.New(errorx.KindInvalidArgument, "hours is a positive whole number, or clear")
				}
				if err := s.SetLimit(cmd.Context(), org, hours); err != nil {
					return err
				}
				cmd.Println(args[0] + " limit " + args[1] + " bot-hours a month")
				return nil
			})
		},
	})
	return cmd
}

// withBotStore opens the database for run and closes it after.
func withBotStore(cmd *cobra.Command, run func(*botpg.Store) error) error {
	pool, err := openPool(cmd.Context())
	if err != nil {
		return err
	}
	defer pool.Close()
	return run(botpg.New(pool))
}
