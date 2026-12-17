package bot

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// AvailabilityStatus is a bot's availability: whether it can take a
// message, or that garam cannot tell.
type AvailabilityStatus string

// The statuses an availability holds. True and False are the place's
// word, Unknown is garam's own (ADR-0197 decision 2).
const (
	AvailabilityTrue    AvailabilityStatus = "True"
	AvailabilityFalse   AvailabilityStatus = "False"
	AvailabilityUnknown AvailabilityStatus = "Unknown"
)

// The reasons garam itself gives for an Unknown availability, and the
// one it gives for a condition it cannot take (ADR-0197 decision 2).
const (
	ReasonPlaceUnreachable = "PlaceUnreachable"
	ReasonReportStale      = "ReportStale"
	ReasonNotReported      = "NotReported"
	ReasonUnrecognized     = "Unrecognized"
)

// The bounds on the clock that ages a report (interface 4 REP-11).
const (
	// DefaultContactInterval is the interval of a report that sends
	// none.
	DefaultContactInterval = 300 * time.Second
	// ContactGrace is what garam waits past a place's contact interval
	// before it calls the place unreachable.
	ContactGrace = 60 * time.Second
	// ReportStaleAfter is how long past its arrival a report is the
	// latest garam trusts.
	ReportStaleAfter = 360 * time.Second
	// AvailabilityRecheck is the longest a deadline passes unjudged.
	AvailabilityRecheck = 30 * time.Second
	// minContactInterval and maxContactInterval bound a
	// connector.contactInterval garam takes.
	minContactInterval = 30 * time.Second
	maxContactInterval = 300 * time.Second
)

// conditionAvailable is the type of the condition a bot's availability
// is read from (interface 1 STA-2).
const conditionAvailable = "Available"

// reportedReasons are the reasons interface 1 STA-2 names for a
// condition `Available`, and the only ones garam answers as the
// place's.
var reportedReasons = []string{
	"Available", "Starting", "WaitingForWorkspace", "WaitingForGateway",
	"HarnessMismatch", "AdapterUnavailable", "MessageSourceUnavailable",
	"NoWorkspace", "NoMessageSource", "Stopped", "BotInvalid", "Failed",
	"Unresponsive", "NotReady", ReasonEgressLimit, ReasonQueued, ReasonDiskFull,
}

// ReasonQueued is the reason STA-2 names, from interface 1's release
// 0.12.0, for a bot its place holds in a queue until its cluster has
// room for its workspace; the condition's message carries its place
// as "position N of M" (garam#2743).
const ReasonQueued = "Queued"

// ReasonEgressLimit is the reason STA-2 names, from interface 1's
// release 0.11.0, for a bot whose workspace its place stopped for its
// egress. A change into it on a metered instance is kept as a
// NoticeEgressLimit (garam#2902).
const ReasonEgressLimit = "EgressLimit"

// ReasonDiskFull is the reason STA-2 names, from interface 1's release
// 0.12.0, for a bot whose workspace its place stopped because its data
// volume, the disk its organization's plan gives it, was full. A change
// into it on a metered instance is kept as a NoticeDiskFull
// (garam#2747).
const ReasonDiskFull = "DiskFull"

// ReasonConcurrentBotCap is the reason, from interface 4's release
// 0.7.0 (REP-11), of a bot whose place refused its declaration past the
// cap of concurrent bots its organization's plan admits. A change into
// it on a metered instance is kept as a NoticeConcurrentBotCap
// (garam#2744).
const ReasonConcurrentBotCap = "ConcurrentBotCap"

// Notice is the kind of the notice an organization is told of once for
// each change of a bot into v, as the place reported it, and empty
// where v is told of nothing.
func (v Verdict) Notice() string {
	if v.Status != AvailabilityFalse {
		return ""
	}
	switch v.Reason {
	case ReasonEgressLimit:
		return NoticeEgressLimit
	case ReasonConcurrentBotCap:
		return NoticeConcurrentBotCap
	case ReasonDiskFull:
		return NoticeDiskFull
	}
	return ""
}

// ContactInterval is a report's connector.contactInterval: how often
// its client promises an authenticated request (REP-11). One outside
// 30 to 300 whole seconds is read as none, so a report that carries it
// is kept as the interface's compatibility rules say.
type ContactInterval time.Duration

// UnmarshalJSON reads seconds, and zero for anything but a whole number
// from 30 to 300.
func (c *ContactInterval) UnmarshalJSON(b []byte) error {
	*c = 0
	seconds, err := strconv.ParseFloat(string(bytes.TrimSpace(b)), 64)
	if err != nil || seconds != math.Trunc(seconds) {
		return nil
	}
	d := time.Duration(seconds) * time.Second
	if seconds >= float64(minContactInterval/time.Second) && seconds <= float64(maxContactInterval/time.Second) {
		*c = ContactInterval(d)
	}
	return nil
}

// MarshalJSON writes seconds.
func (c ContactInterval) MarshalJSON() ([]byte, error) {
	return strconv.AppendInt(nil, int64(time.Duration(c)/time.Second), 10), nil
}

// Duration is the interval, DefaultContactInterval where the report
// sent none.
func (c ContactInterval) Duration() time.Duration {
	if c == 0 {
		return DefaultContactInterval
	}
	return time.Duration(c)
}

// AvailabilityEvidence is everything a judgement reads: the latest
// report garam holds for the bot's place, when it arrived by garam's
// clock, and the place's last contact by the same clock.
type AvailabilityEvidence struct {
	Report        *Report
	ReceivedAt    time.Time
	LastContactAt *time.Time
}

// Verdict is a bot's availability before garam stamps it with a
// version: the status and reason, the generation the place ran, and
// the condition as the place reported it.
type Verdict struct {
	Status             AvailabilityStatus
	Reason             string
	ObservedGeneration *int64
	// Reported is the Available condition as the place wrote it, display
	// data (REP-9); nil where the report holds none.
	Reported json.RawMessage
}

// Judge is bot's availability on evidence at now, by garam's clock and
// in REP-11's order: the place silent, the report stale, the bot refused
// past its plan's cap, the bot not in the report, and otherwise the
// reported condition. A place's own
// times are never compared with now (ADR-0197 decision 3).
func Judge(botID string, e AvailabilityEvidence, now time.Time) Verdict {
	if e.LastContactAt != nil {
		interval := DefaultContactInterval
		if e.Report != nil {
			interval = e.Report.Connector.ContactInterval.Duration()
		}
		if now.After(e.LastContactAt.Add(interval + ContactGrace)) {
			return Verdict{Status: AvailabilityUnknown, Reason: ReasonPlaceUnreachable}
		}
	}
	if e.Report != nil && now.After(e.ReceivedAt.Add(ReportStaleAfter)) {
		return Verdict{Status: AvailabilityUnknown, Reason: ReasonReportStale}
	}
	raw := e.Report.availableCondition(botID)
	if raw == nil && e.Report.refusedPastCap(botID) {
		return Verdict{Status: AvailabilityFalse, Reason: ReasonConcurrentBotCap}
	}
	if raw == nil {
		return Verdict{Status: AvailabilityUnknown, Reason: ReasonNotReported}
	}
	return judgeCondition(raw)
}

// availableCondition is the condition `Available` of the object a
// garam-owned declaration botID is reported as, nil where there is
// none. r may be nil.
func (r *Report) availableCondition(botID string) json.RawMessage {
	if r == nil {
		return nil
	}
	for _, o := range r.Objects {
		if o.Kind != "Bot" || o.Owner != OwnerGaram || o.DeclarationID != botID {
			continue
		}
		var status struct {
			Conditions []json.RawMessage `json:"conditions"`
		}
		if json.Unmarshal(o.Status, &status) != nil {
			return nil
		}
		for _, c := range status.Conditions {
			var typed struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(c, &typed) == nil && typed.Type == conditionAvailable {
				return c
			}
		}
		return nil
	}
	return nil
}

// judgeCondition takes the status, reason and observed generation of a
// reported condition, and only the values STA-2 names (REP-10). A
// status that is none of True, False and Unknown is Unrecognized and
// Unknown; a reason STA-2 does not name is Unrecognized and the status
// stands, so a later release's reason acts as the status alone.
func judgeCondition(raw json.RawMessage) Verdict {
	var c struct {
		Status             string `json:"status"`
		Reason             string `json:"reason"`
		ObservedGeneration *int64 `json:"observedGeneration"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return Verdict{Status: AvailabilityUnknown, Reason: ReasonUnrecognized, Reported: raw}
	}
	v := Verdict{Reason: ReasonUnrecognized, ObservedGeneration: c.ObservedGeneration, Reported: raw}
	switch AvailabilityStatus(c.Status) {
	case AvailabilityTrue, AvailabilityFalse, AvailabilityUnknown:
		v.Status = AvailabilityStatus(c.Status)
	default:
		v.Status = AvailabilityUnknown
		return v
	}
	if slices.Contains(reportedReasons, c.Reason) {
		v.Reason = c.Reason
	}
	return v
}

// Availability is a bot's availability as garam answers it: the
// verdict, since when garam holds it, and the version a watcher's
// cursor names.
type Availability struct {
	Bot     grn.GRN
	Place   grn.GRN
	Verdict Verdict
	// Since is garam's time of the last change of status or reason.
	Since time.Time
	// Version moves with each change of status or reason.
	Version int64
	// LastContactAt is the place's last contact by garam's clock; nil
	// where it made none.
	LastContactAt *time.Time
	// ObservedAt is the latest report's observedAt, the place's own
	// time and display data; zero where there is no report.
	ObservedAt time.Time
}
