package cli

import (
	"crypto/x509"
	"os"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/errorx"
)

// instanceConnection reads where an instance's connector reaches garam,
// which `serve api` answers beside each registration token so the person
// registering a cluster can hand the connector all of it (garam#2996):
// the machine listener's external origin, GARAM_MACHINE_ISSUER, which is
// its URL as a connector outside the deployment dials it and the origin
// every proof names, as a connector's registration already prefers it
// (ADR-0214); and the root GARAM_MACHINE_SERVER_ROOT_FILE names, the one
// `serve machine` reads. GARAM_MACHINE_TOKEN_URL is not read here: it
// may be a name only the deployment's own cluster resolves.
//
// The root file unset answers nil, and the API answers no connection.
// Set, the issuer is required and the file must hold a certificate, so
// a deployment never hands a connector part of where garam is.
func instanceConnection() (*apigen.InstanceConnection, error) {
	rootFile := envOr(envMachineServerRootFile, "")
	if rootFile == "" {
		return nil, nil
	}
	issuer, err := message.ParseIssuer(envOr(envMachineIssuer, ""))
	if err != nil {
		return nil, errorx.Wrap(err, string(envMachineIssuer)+" is required where "+string(envMachineServerRootFile)+" is set")
	}
	root, err := os.ReadFile(rootFile)
	if err != nil {
		return nil, errorx.Wrap(err, string(envMachineServerRootFile), errorx.KindInvalidArgument)
	}
	if !x509.NewCertPool().AppendCertsFromPEM(root) {
		return nil, errorx.New(errorx.KindInvalidArgument,
			string(envMachineServerRootFile)+": no certificate in "+rootFile)
	}
	return &apigen.InstanceConnection{Url: string(issuer), MachineOrigin: string(issuer), RootCertificate: string(root)}, nil
}
