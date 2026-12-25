package preview

import "time"

// SetRecheckEvery sets how often h asks again about a session.
func (h *Host) SetRecheckEvery(d time.Duration) { h.recheckEvery = d }
