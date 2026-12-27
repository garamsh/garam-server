package bot

import (
	"bytes"
	"encoding/json"
	"regexp"

	"github.com/garamsh/garam/lib/errorx"
)

// DefaultEngine is the engine a new Bot is made with where the server's
// setting names none. A declaration stored with no engine means this one
// whatever the setting says (garam-server ADR-0437).
const DefaultEngine = "claude-code"

// engineName is the form of interface 1's spec.agent.harness, which
// lists no names.
var engineName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// ParseEngine answers value as the engine new Bots are made with,
// DefaultEngine where it is empty, refusing one no declaration could
// name. A name this build does not know is taken as it stands.
func ParseEngine(value string) (string, error) {
	if value == "" {
		return DefaultEngine, nil
	}
	if len(value) > 63 || !engineName.MatchString(value) {
		return "", errorx.New(errorx.KindInvalidArgument, "an engine name is a DNS label of 63 characters or fewer")
	}
	return value, nil
}

// WithDefaultHarness answers raw, the object of a declaration about to
// be made, with spec.agent.harness engine where it is a Bot whose
// agent names none. A Bot that names one, one with no agent and any
// other object are answered as they are; the parser says what is wrong
// with one it refuses. It is for a new declaration only: the engine of a
// Bot that exists is what its declaration says.
func WithDefaultHarness(raw []byte, engine string) ([]byte, error) {
	var parsed map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&parsed) != nil || parsed["kind"] != BotKind {
		return raw, nil
	}
	spec, _ := parsed["spec"].(map[string]any)
	agent, ok := spec["agent"].(map[string]any)
	if !ok {
		return raw, nil
	}
	if _, named := agent["harness"]; named {
		return raw, nil
	}
	agent["harness"] = engine
	out, err := json.Marshal(parsed)
	if err != nil {
		return nil, errorx.Wrap(err, "encode a declared object", errorx.KindInternal)
	}
	return out, nil
}
