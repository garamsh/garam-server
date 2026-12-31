package blob

import "io"

// Limit hands out the first limit bytes of r and then ErrTooLarge where r
// holds more, or what r ends with. It is for adapters' Stream.
func Limit(r io.ReadCloser, limit int64) io.ReadCloser {
	return &limited{ReadCloser: r, left: max(limit, 0)}
}

type limited struct {
	io.ReadCloser
	left int64
}

func (l *limited) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if l.left == 0 {
		// One byte more says whether the object ends here.
		var past [1]byte
		n, err := l.ReadCloser.Read(past[:])
		if n > 0 {
			return 0, ErrTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.ReadCloser.Read(p)
	l.left -= int64(n)
	return n, err
}
