// Command garam is the platform's server binary (ADR-0003, ADR-0132).
// All wiring lives in internal/cli; main only executes the command
// tree. A failure ends the process with 1, whichever command failed.
package main

import (
	"log/slog"
	"os"

	// The zone database is carried in the binary, so a time zone a
	// request names is found in an image that holds none (a view's
	// timeZone, ADR-0363).
	_ "time/tzdata"

	"github.com/garamsh/garam-server/platform/internal/cli"
)

func main() {
	if err := cli.NewRootCommand().Execute(); err != nil {
		slog.Error("garam exited", slog.String("error", err.Error()))
		os.Exit(1)
	}
}
