package skill

// Offer is a skill that is on and goes to a bot.
type Offer struct {
	ID string
	// InUse is the version in use, and Given the one the bot is given, 0
	// where it is given none.
	InUse, Given int
	// Seated is that the bot sits in a seat, so that its owner accepts
	// each version.
	Seated bool
	// ToAll is that it goes to every bot of the organization, Named that
	// it names this one, and Through the teams named that the bot is in.
	// What is given to all names no other place.
	ToAll, Named bool
	Through      []string
}

// Waits says whether the version in use waits for the bot's owner.
func (o Offer) Waits() bool { return o.Seated && o.Given != o.InUse }

// Accepted is a version a bot's owner accepts.
type Accepted struct {
	ID      string
	Version int
}
