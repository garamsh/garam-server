package agentemail

import (
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

// ThreadPageBytes bounds what is sealed of the emails of one page of a
// thread; a page has one email at least.
const ThreadPageBytes = 4 << 20

// ThreadLine is one email of a thread as it is listed, before it is
// read.
type ThreadLine struct {
	At   time.Time
	ID   uuid.UUID
	Size int64
}

// ThreadPage reads one page of the lines listed of a thread, of size
// emails at most, where lines holds one more if there is one. read
// answers false for an email that went since it was listed, which is
// left out. The cursor is where the next page begins, nil at the end: it
// is of the last line gone through, read or not, so a page of emails
// that went still leads on.
func ThreadPage(lines []ThreadLine, size int,
	read func(int) (Message, bool, error)) ([]Message, *listfilter.Cursor, error) {
	messages := make([]Message, 0, min(len(lines), size))
	var sealed int64
	for i, line := range lines {
		sealed += line.Size
		if i == size || sealed > ThreadPageBytes && len(messages) > 0 {
			last := lines[i-1]
			next := listfilter.At(last.At, last.ID.String())
			return messages, &next, nil
		}
		one, there, err := read(i)
		if err != nil {
			return nil, nil, err
		}
		if there {
			one.At = line.At
			messages = append(messages, one)
		}
	}
	return messages, nil, nil
}
