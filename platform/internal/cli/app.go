package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// newAppCommand is the deployment's say over the apps organizations
// registered (ADR-0192 decision 3): what is published, and what stays.
func newAppCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "app", Short: "Review and remove registered apps"}
	var reason string
	approve := &cobra.Command{
		Use:   "approve <app-grn> <review-number>",
		Short: "Publish what an app's pending review asks for",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			number, err := reviewNumber(args[1])
			if err != nil {
				return err
			}
			return changeRegisteredApp(cmd, args[0], false, func(a *app.App) error { return a.Approve(number) })
		},
	}
	reject := &cobra.Command{
		Use:   "reject <app-grn> <review-number> --reason <text>",
		Short: "Refuse an app's pending review, with a reason its owner reads",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			number, err := reviewNumber(args[1])
			if err != nil {
				return err
			}
			return changeRegisteredApp(cmd, args[0], false, func(a *app.App) error { return a.Reject(number, reason) })
		},
	}
	reject.Flags().StringVar(&reason, "reason", "", "why, as the owning organization reads it")
	unpublish := &cobra.Command{
		Use:   "unpublish <app-grn>",
		Short: "Make an app private and uninstall it from every other organization",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withRegisteredApp(cmd, args[0], func(l app.Lifecycle, a *app.App) error {
				removed, err := l.Unpublish(cmd.Context(), app.DeploymentActor, a.GRN)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "unpublished %s, uninstalled %d\n", a.GRN, len(removed))
				return err
			})
		},
	}
	remove := &cobra.Command{
		Use:   "delete <app-grn>",
		Short: "Delete an app and every installation of it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withRegisteredApp(cmd, args[0], func(l app.Lifecycle, a *app.App) error {
				removed, err := l.Delete(cmd.Context(), app.DeploymentActor, a)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "deleted %s, uninstalled %d\n", a.GRN, len(removed))
				return err
			})
		},
	}
	cmd.AddCommand(approve, reject, unpublish, remove)
	return cmd
}

func reviewNumber(raw string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, errorx.New(errorx.KindInvalidArgument, "a review number is a positive integer")
	}
	return n, nil
}

// changeRegisteredApp applies change to the app, then withdraws from
// every installation what its approved request no longer holds.
func changeRegisteredApp(cmd *cobra.Command, raw string, force bool, change func(*app.App) error) error {
	return withRegisteredApp(cmd, raw, func(l app.Lifecycle, a *app.App) error {
		changed, err := l.Change(cmd.Context(), app.DeploymentActor, a.GRN, force, change)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s is %s\n", changed.GRN, changed.Visibility)
		return err
	})
}

// withRegisteredApp runs do on the app raw names, refusing one the
// platform registered, which only the deployment's configuration
// changes.
func withRegisteredApp(cmd *cobra.Command, raw string, do func(app.Lifecycle, *app.App) error) error {
	g, err := grn.Parse(raw)
	if err != nil {
		return err
	}
	if g.Organization == grn.RootOwner {
		return app.ErrPlatformApp
	}
	cmd.SetContext(orgchange.ByGaram(cmd.Context()))
	pool, err := openPool(cmd.Context())
	if err != nil {
		return err
	}
	defer pool.Close()
	_, policies, closePolicies, err := dialPolicyClients()
	if err != nil {
		return err
	}
	defer closePolicies()
	records := apppg.New(pool)
	a, err := records.GetApp(cmd.Context(), g)
	if err != nil {
		return err
	}
	return do(app.Lifecycle{Store: records, Policies: countedRelay(policies, pool), BotTokens: botpg.New(pool, nil)}, a)
}
