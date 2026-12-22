package integration_test

import (
	"crypto/rand"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document/blob/s3"
	"github.com/garamsh/garam-server/platform/tests/blobstore"
)

func TestBlobStore_S3(t *testing.T) {
	endpoint := os.Getenv("GARAM_TEST_S3_ENDPOINT")
	require.NotEmpty(t, endpoint, "GARAM_TEST_S3_ENDPOINT is not set; run `make db-up integration`")
	// The stack's own credential and bucket, as compose writes them,
	// and a prefix of this run's own, so what an earlier run left is
	// not listed.
	store, err := s3.New(s3.Config{
		Endpoint: endpoint, Region: "us-east-1", Bucket: "garam-cowork",
		Prefix:    "integration/" + rand.Text() + "/",
		AccessKey: "garam", SecretKey: "garam-local-store",
	})
	require.NoError(t, err)
	blobstore.Run(t, store)
}
