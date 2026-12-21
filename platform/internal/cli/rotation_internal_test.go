package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"

	connectionspec "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
)

func TestClusterRouteURLs_NameTheRouteBesideTheTokenURLAndUnderTheIssuer(t *testing.T) {
	const token = "https://garam-machine.garam.svc:8443/oauth/token"
	beside := "https://garam-machine.garam.svc:8443" + clusterRotationPath

	assert.Equal(t, []string{beside, "https://machine.garam.test:8443" + clusterRotationPath},
		clusterRouteURLs(token, "https://machine.garam.test:8443", clusterRotationPath))
	assert.Equal(t, []string{beside}, clusterRouteURLs(token, "https://garam-machine.garam.svc:8443", clusterRotationPath))
	assert.Equal(t, []string{beside}, clusterRouteURLs(token, "", clusterRotationPath))
	assert.Nil(t, clusterRouteURLs("https://machine.garam.test/token", "https://machine.garam.test", clusterRotationPath))
	assert.Equal(t, []string{"https://garam-machine.garam.svc:8443" + connectionspec.WorkloadIdentityPath},
		clusterRouteURLs(token, "", connectionspec.WorkloadIdentityPath))
}
