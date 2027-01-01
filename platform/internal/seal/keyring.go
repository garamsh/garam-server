package seal

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/garamsh/garam/lib/errorx"
)

// retryRootAfter is how long the root key is not asked again after it
// could not be reached. One call asks when it has passed and the others
// are refused at once, so a root that hangs does not hold every request
// and its database connection for the length of a timeout.
const retryRootAfter = 5 * time.Second

// Keyring makes and opens space keys with the root key. A key it opened
// is kept in memory for the life of the process, by what it is wrapped
// as: a wrapped key is read from the database every time, so a key
// whose row is gone is not used again, nor one an aborted transaction
// made.
//
// Callers that need one key at once share one call for it. The call is
// not its first caller's, so one that leaves ends it for nobody else.
type Keyring struct {
	root  Root
	now   func() time.Time
	calls singleflight.Group
	words bool

	mu      sync.Mutex
	opened  map[string][keySize]byte
	down    error
	retryAt time.Time
}

// NewKeyring constructs a Keyring over root.
func NewKeyring(root Root) *Keyring {
	return &Keyring{root: root, now: time.Now, opened: map[string][keySize]byte{}}
}

// SealingWords has what is written of the scope Words sealed where on is
// set. Until then it is kept in plaintext, for the servers of a release
// that reads no sealed one; what is sealed is opened either way.
func (k *Keyring) SealingWords(on bool) *Keyring {
	k.words = on
	return k
}

// SealsWords is whether what is written of the scope Words is sealed.
func (k *Keyring) SealsWords() bool { return k.words }

// New makes a version of owner's space key and answers it wrapped.
func (k *Keyring) New(ctx context.Context, owner Owner, version int32) (string, error) {
	binding := keyBinding(owner, version)
	wrapped, err := shared(ctx, &k.calls, "new "+string(binding), func(ctx context.Context) (string, error) {
		var key [keySize]byte
		if _, err := rand.Read(key[:]); err != nil {
			return "", errorx.Wrap(err, "cowork: space key", errorx.KindInternal)
		}
		var wrapped string
		err := k.ask(func() (err error) {
			wrapped, err = k.root.Wrap(ctx, slices.Concat(binding, key[:]))
			return err
		})
		if err != nil {
			return "", err
		}
		k.keep(string(binding)+wrapped, key)
		return wrapped, nil
	})
	return wrapped, errorx.Wrap(err, "cowork: wrap a space key")
}

// Opened answers the key wrapped holds where this process has opened or
// made it, and asks nothing.
func (k *Keyring) Opened(owner Owner, version int32, wrapped string) (SpaceKey, bool) {
	key, ok := k.kept(string(keyBinding(owner, version)) + wrapped)
	return SpaceKey{owner: owner, version: version, key: key}, ok
}

// Open answers the key wrapped holds, which is owner's version or does
// not open.
func (k *Keyring) Open(ctx context.Context, owner Owner, version int32, wrapped string) (SpaceKey, error) {
	binding := keyBinding(owner, version)
	// What is kept is found by the binding too, so a wrapped key copied
	// to another owner's row is not answered from memory there.
	name := string(binding) + wrapped
	key, ok := k.kept(name)
	if !ok {
		var err error
		key, err = shared(ctx, &k.calls, "open "+name, func(ctx context.Context) ([keySize]byte, error) {
			return k.unwrap(ctx, binding, name, wrapped)
		})
		if err != nil {
			return SpaceKey{}, errorx.Wrap(err, "cowork: open a space key")
		}
	}
	return SpaceKey{owner: owner, version: version, key: key}, nil
}

// unwrap has the root key open wrapped, and keeps what it held by name.
func (k *Keyring) unwrap(ctx context.Context, binding []byte, name, wrapped string) (key [keySize]byte, err error) {
	// The call before this one may have ended since the caller looked.
	if key, ok := k.kept(name); ok {
		return key, nil
	}
	var plaintext []byte
	err = k.ask(func() (err error) {
		plaintext, err = k.root.Unwrap(ctx, wrapped)
		return err
	})
	if err != nil {
		return key, err
	}
	held, ok := bytes.CutPrefix(plaintext, binding)
	if !ok || len(held) != keySize {
		return key, errorx.New(errorx.KindDataLoss, "cowork: a wrapped space key is not the one its row names")
	}
	copy(key[:], held)
	k.keep(name, key)
	return key, nil
}

// Reach answers whether the root key wraps, which tells a wrapped key
// that does not open from a root key that opens none.
func (k *Keyring) Reach(ctx context.Context) error {
	_, err := shared(ctx, &k.calls, "reach", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, k.ask(func() error {
			_, err := k.root.Wrap(ctx, []byte(reachText))
			return err
		})
	})
	return errorx.Wrap(err, "cowork: reach the root key")
}

// reachText is what Reach wraps, which opens nothing.
const reachText = "garam cowork root key"

// shared has one caller of name at a time run call and the others wait
// for what it answers, each until its own ctx ends. The root bounds how
// long a call takes.
func shared[T any](ctx context.Context, calls *singleflight.Group, name string, call func(context.Context) (T, error)) (T, error) {
	var none T
	if err := ctx.Err(); err != nil {
		return none, err
	}
	done := calls.DoChan(name, func() (any, error) { return call(context.WithoutCancel(ctx)) })
	select {
	case r := <-done:
		if r.Err != nil {
			return none, r.Err
		}
		return r.Val.(T), nil
	case <-ctx.Done():
		return none, ctx.Err()
	}
}

// Rewrap answers wrapped under the root key's latest version.
func (k *Keyring) Rewrap(ctx context.Context, wrapped string) (string, error) {
	var out string
	err := k.ask(func() (err error) {
		out, err = k.root.Rewrap(context.WithoutCancel(ctx), wrapped)
		return err
	})
	return out, errorx.Wrap(err, "cowork: rewrap a space key")
}

func (k *Keyring) kept(name string) ([keySize]byte, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	key, ok := k.opened[name]
	return key, ok
}

func (k *Keyring) keep(name string, key [keySize]byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.opened[name] = key
}

// ask calls the root key, unless it could not be reached less than
// retryRootAfter ago.
func (k *Keyring) ask(call func() error) error {
	k.mu.Lock()
	if k.down != nil {
		if k.now().Before(k.retryAt) {
			err := k.down
			k.mu.Unlock()
			return err
		}
		k.retryAt = k.now().Add(retryRootAfter)
	}
	k.mu.Unlock()

	err := call()

	k.mu.Lock()
	defer k.mu.Unlock()
	if errorx.IsKind(err, errorx.KindUnavailable) {
		k.down, k.retryAt = err, k.now().Add(retryRootAfter)
	} else {
		k.down = nil
	}
	return err
}

// keyBinding is what a space key is wrapped behind: whose it is and
// which version.
func keyBinding(owner Owner, version int32) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(owner.GRN)))
	out = append(out, owner.GRN...)
	return binary.BigEndian.AppendUint32(out, uint32(version))
}
