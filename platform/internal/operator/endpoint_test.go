package operator_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/operator"
)

const (
	inCluster    = "https://garam-machine.garam.svc:8443/oauth/token"
	publicIssuer = "https://machine.garam.test:8443"
)

func TestTokenEndpoint_AcceptsTheConfiguredURLTheIssuersAndTheIssuer(t *testing.T) {
	endpoint := operator.NewTokenEndpoint(inCluster, publicIssuer)

	for _, aud := range []string{inCluster, publicIssuer + "/oauth/token", publicIssuer} {
		assert.True(t, endpoint.Accepts(aud), aud)
	}
	for _, aud := range []string{
		"",
		"https://other.test:8443/oauth/token",
		"https://other.test:8443",
		publicIssuer + "/",
		publicIssuer + "/oauth/token/",
		"https://MACHINE.garam.test:8443/oauth/token",
		"https://machine.garam.test/oauth/token",
		"https://garam-machine.garam.svc:8443",
	} {
		assert.False(t, endpoint.Accepts(aud), "%q", aud)
	}
	assert.False(t, operator.NewTokenEndpoint("", publicIssuer).Accepts(publicIssuer),
		"no configured URL serves no exchange")
}

func TestTokenEndpoint_RegistrationAnswersTheIssuersOnlyWhereTheHostsDiffer(t *testing.T) {
	for name, c := range map[string]struct{ configured, issuer, want string }{
		"another host":     {inCluster, publicIssuer, publicIssuer + "/oauth/token"},
		"another port":     {inCluster, "https://garam-machine.garam.svc:9443", "https://garam-machine.garam.svc:9443/oauth/token"},
		"the same host":    {inCluster, "https://garam-machine.garam.svc:8443", inCluster},
		"no issuer":        {inCluster, "", inCluster},
		"no configuration": {"", publicIssuer, ""},
	} {
		assert.Equal(t, c.want, operator.NewTokenEndpoint(c.configured, c.issuer).Registration(), name)
	}
}
