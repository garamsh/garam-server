package cli

import (
	"github.com/spf13/cobra"

	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// newDefaultClusterCommand constructs `garam default-cluster operator
// <operator-grn>`: which operator is the default cluster's, the one
// that lists the default instances and obtains a registration token for
// each (ADR-0246 decision 3). No route writes it, so no organization
// can name its own operator the cluster's.
func newDefaultClusterCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "default-cluster",
		Short: "Register the operator that serves the default bot cluster",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "operator <operator-grn>",
		Short: "Record which operator is the default cluster's, replacing any earlier",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			g, err := grn.Parse(args[0])
			if err != nil || g.ServiceType != operator.ServiceType {
				return errorx.New(errorx.KindInvalidArgument, "operator-grn names an operator: grn:<org>/operator/<id>")
			}
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			if err := apppg.New(pool).SetDefaultClusterOperator(cmd.Context(), g); err != nil {
				return err
			}
			cmd.Println(g.String() + " serves the default cluster")
			return nil
		},
	})
	return cmd
}

// defaultClusterOn reads whether the deployment turned the default
// cluster on (ADR-0325 decision 1). Unset, it is off: an organization
// is written without its installation and instance, the routes answer
// them as not there, and the machine listener serves the default
// cluster's operator nothing.
func defaultClusterOn() (bool, error) {
	return envBool(envDefaultCluster, "false")
}
