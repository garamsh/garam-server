package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClusterRotationURLs_NameTheRouteBesideTheTokenURLAndUnderTheIssuer(t *testing.T) {
	const token = "https://garam-machine.garam.svc:8443/oauth/token"
	beside := "https://garam-machine.garam.svc:8443" + clusterRotationPath

	assert.Equal(t, []string{beside, "https://machine.garam.test:8443" + clusterRotationPath},
		clusterRotationURLs(token, "https://machine.garam.test:8443"))
	assert.Equal(t, []string{beside}, clusterRotationURLs(token, "https://garam-machine.garam.svc:8443"))
	assert.Equal(t, []string{beside}, clusterRotationURLs(token, ""))
	assert.Nil(t, clusterRotationURLs("https://machine.garam.test/token", "https://machine.garam.test"))
}
