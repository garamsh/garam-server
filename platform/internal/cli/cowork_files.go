package cli

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/blob/s3"
	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam/lib/errorx"
)

// coworkFileStoreEnv names the store of Cowork files. All are set or
// none.
var coworkFileStoreEnv = []envName{
	envCoworkS3Endpoint, envCoworkS3Region, envCoworkS3Bucket, envCoworkS3Prefix,
	envCoworkS3AccessKeyFile, envCoworkS3SecretKeyFile,
}

// coworkFilesClearedEvery is how often lapsed uploads and the objects of
// deleted files are cleared away (ADR-0385 decision 5).
const coworkFilesClearedEvery = time.Minute

// coworkFiles is what a deployment says about Cowork files (ADR-0385).
type coworkFiles struct {
	// Store is nil where the deployment names no store.
	Store blob.Store
	// FileLimit and FilesLimit are the most bytes of one file, and of
	// an organization's files.
	FileLimit, FilesLimit int64
	// ExportsLimit is the most bytes every file of a company's data holds
	// together (ADR-0479 decision 2).
	ExportsLimit int64
	// Keep is how long a deleted file's objects stay in the store.
	Keep time.Duration
}

// coworkFileSettings reads the store and the limits of Cowork files. It
// does not reach the store, so a deployment starts while it is down.
func coworkFileSettings() (coworkFiles, error) {
	files := coworkFiles{}
	var err error
	if files.FileLimit, err = bytesLimit(envCoworkFileLimit, 500<<20); err != nil {
		return coworkFiles{}, err
	}
	if files.FilesLimit, err = bytesLimit(envCoworkFilesLimit, 10<<30); err != nil {
		return coworkFiles{}, err
	}
	if files.ExportsLimit, err = bytesLimit(envOrgExportsLimit, 100<<30); err != nil {
		return coworkFiles{}, err
	}
	files.Keep, err = time.ParseDuration(envOr(envCoworkFileKeep, "168h"))
	if err != nil || files.Keep <= 0 {
		return coworkFiles{}, errorx.New(errorx.KindInvalidArgument,
			string(envCoworkFileKeep)+" is a positive duration, such as 168h")
	}

	var set, unset []string
	for _, e := range coworkFileStoreEnv {
		if envOr(e, "") == "" {
			unset = append(unset, string(e))
		} else {
			set = append(set, string(e))
		}
	}
	if len(set) == 0 {
		return files, nil
	}
	if len(unset) > 0 {
		return coworkFiles{}, errorx.New(errorx.KindInvalidArgument,
			"the Cowork file store is set in part: "+strings.Join(unset, ", ")+" missing beside "+strings.Join(set, ", "))
	}
	accessKey, err := credentialFile(envCoworkS3AccessKeyFile)
	if err != nil {
		return coworkFiles{}, err
	}
	secretKey, err := credentialFile(envCoworkS3SecretKeyFile)
	if err != nil {
		return coworkFiles{}, err
	}
	store, err := s3.New(s3.Config{
		Endpoint:  envOr(envCoworkS3Endpoint, ""),
		Region:    envOr(envCoworkS3Region, ""),
		Bucket:    envOr(envCoworkS3Bucket, ""),
		Prefix:    envOr(envCoworkS3Prefix, ""),
		AccessKey: accessKey,
		SecretKey: secretKey,
	})
	if err != nil {
		return coworkFiles{}, errorx.Wrap(err, string(envCoworkS3Endpoint))
	}
	files.Store = store
	return files, nil
}

func bytesLimit(name envName, fallback int64) (int64, error) {
	raw := envOr(name, "")
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return 0, errorx.New(errorx.KindInvalidArgument, string(name)+" is a positive whole number of bytes")
	}
	return n, nil
}

// credentialFile reads one half of the store's credential from the file
// name names, under the key file rule (ADR-0015).
func credentialFile(name envName) (string, error) {
	b, err := keyfile.Read(envOr(name, ""))
	if err != nil {
		return "", errorx.Wrap(err, string(name))
	}
	value := strings.TrimRight(string(b), "\r\n")
	if value == "" {
		return "", errorx.New(errorx.KindInvalidArgument, string(name)+" names an empty file")
	}
	return value, nil
}

// reachCoworkFileStore lists the store once and logs what it answered,
// so a deployment learns at start that its settings do not reach it.
func reachCoworkFileStore(ctx context.Context, logger *slog.Logger, store blob.Store) {
	for _, err := range store.List(ctx) {
		if err != nil {
			logger.Warn("the cowork file store is not reached", slog.String("error", err.Error()))
			return
		}
		break
	}
	logger.Info("the cowork file store is reached")
}
