package cli

import (
	"github.com/spf13/cobra"

	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// newInstallationCommand constructs `garam installation revoke|reissue
// <grn>`: how the deployment stops and restores one organization's
// installation of an app every organization holds (ADR-0192 decision 4,
// ADR-0129 decision 7). No route and no role does either. A revoked
// installation exchanges no assertion and holds none of its fixed
// policies; a token it was already issued lives out its five minutes.
func newInstallationCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "installation",
		Short: "Revoke and re-issue one organization's installation of an automatically installed app",
	}
	for _, act := range []struct {
		use, short, done string
		revoked          bool
	}{
		{"revoke", "Stop the installation authenticating", "revoked", true},
		{"reissue", "Let a revoked installation authenticate again", "re-issued", false},
	} {
		cmd.AddCommand(&cobra.Command{
			Use:   act.use + " <installation-grn>",
			Short: act.short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				g, err := grn.Parse(args[0])
				if err != nil {
					return errorx.Wrap(err, "installation", errorx.KindInvalidArgument)
				}
				cmd.SetContext(orgchange.ByGaram(cmd.Context()))
				pool, err := openPool(cmd.Context())
				if err != nil {
					return err
				}
				defer pool.Close()
				if err := apppg.New(pool).SetInstallationRevoked(cmd.Context(), g, act.revoked); err != nil {
					return err
				}
				cmd.Println(act.done + " " + g.String())
				return nil
			},
		})
	}
	return cmd
}
