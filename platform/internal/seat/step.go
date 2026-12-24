package seat

// State is where a seat stands.
type State string

const (
	// Open has nobody asked and no bot.
	Open State = "open"
	// Asked waits for a member's answer.
	Asked State = "asked"
	// Applied waits for the organization's.
	Applied State = "applied"
	// Filled has a member's bot in it.
	Filled State = "filled"
	// Gone is no seat any more.
	Gone State = ""
)

// Step is what somebody does to a seat.
type Step string

const (
	Ask                Step = "ask"
	Apply              Step = "apply"
	Approve            Step = "approve"
	DeclineApplication Step = "decline an application"
	Withdraw           Step = "withdraw an application"
	Accept             Step = "accept"
	Decline            Step = "decline"
	TakeBack           Step = "take back"
	AnswerTerms        Step = "answer new terms"
	MovePC             Step = "move to another PC"
	Remove             Step = "remove"
)

// steps is each step's state before and after it.
var steps = map[Step]struct{ from, to State }{
	Ask:                {Open, Asked},
	Apply:              {Open, Applied},
	Approve:            {Applied, Asked},
	DeclineApplication: {Applied, Open},
	Withdraw:           {Applied, Open},
	Accept:             {Asked, Filled},
	Decline:            {Asked, Open},
	TakeBack:           {Asked, Open},
	AnswerTerms:        {Filled, Filled},
	MovePC:             {Filled, Filled},
	Remove:             {Filled, Open},
}

// After is the state a step leaves a seat in, or ErrState where the
// step is not one from the state it has. provisional is a seat an
// application made and the organization has not agreed to: it goes with
// the application. A member's leaving is the database's step (migration
// 000210), which ends the same way.
func After(from State, provisional bool, step Step) (State, error) {
	s, known := steps[step]
	if !known || s.from != from {
		return from, ErrState
	}
	if s.to == Open && provisional {
		return Gone, nil
	}
	return s.to, nil
}
