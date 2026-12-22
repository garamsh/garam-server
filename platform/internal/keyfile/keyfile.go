// Package keyfile holds the rule key material is read under (ADR-0015):
// a file only the reading process's owner can reach. The one exception
// is an identity token a kubelet projects (ReadProjected). The rule is
// neither certificates nor listeners, so it lives here once for every
// process that opens one.
package keyfile

import (
	"io"
	"io/fs"
	"os"
	"syscall"

	"github.com/garamsh/garam/lib/errorx"
)

// Read returns the contents of path, refusing a file any group or other
// user can reach or one owned by a user other than the process. The
// mode and owner are read from the open descriptor rather than the
// path, so there is no window between the check and the read.
func Read(path string) ([]byte, error) { return read(path, ownerOnly) }

// ReadProjected returns the contents of path under the rule a kubelet's
// projected service account token can meet (ADR-0379). In a pod with an
// fsGroup the kubelet gives the token to that group with mode 0640, and
// leaves it owned by root where the pod's containers run as more than
// one user. So the file's group may read it and root may own it. A file
// its group can write, or any other user can reach, is refused as Read
// refuses it.
func ReadProjected(path string) ([]byte, error) { return read(path, projected) }

// rule reports what is wrong with a file of mode and owner for the
// process running as uid, and nothing where it may be read.
type rule func(mode fs.FileMode, owner, uid uint64) string

func ownerOnly(mode fs.FileMode, owner, uid uint64) string {
	if mode.Perm()&0o077 != 0 {
		return "file is readable beyond its owner"
	}
	// Owner-only bits protect nothing from a process that is not the
	// owner, so the mode above is only half the rule.
	if owner != uid {
		return "file is owned by another user"
	}
	return ""
}

func projected(mode fs.FileMode, owner, uid uint64) string {
	if mode.Perm()&0o037 != 0 {
		return "file is reachable beyond its owner and its group's reading"
	}
	if owner != uid && owner != 0 {
		return "file is owned by another user"
	}
	return ""
}

func read(path string, broken rule) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errorx.Wrap(err, "keyfile: open", errorx.KindInvalidArgument)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, errorx.Wrap(err, "keyfile: stat", errorx.KindInvalidArgument)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, errorx.New(errorx.KindInvalidArgument, "keyfile: file ownership is unreadable")
	}
	if why := broken(info.Mode(), uint64(stat.Uid), uint64(os.Getuid())); why != "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "keyfile: "+why)
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, errorx.Wrap(err, "keyfile: read", errorx.KindInvalidArgument)
	}
	return raw, nil
}
