package bot

import (
	"context"
	"encoding/json"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	botv1 "github.com/garamsh/garam/bot/api/declaration/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// workspaceStopField is the Bot's spec field that carries someone's
// word to stop the bot until a start after it (interface 1's PAUSE-1,
// release 0.20.0; garam-bot ADR 0154).
const workspaceStopField = "workspaceStop"

// ReasonPaused is the reason STA-2 names, from interface 1's release
// 0.20.0, for a bot someone stopped.
const ReasonPaused = botv1.ReasonPaused

// StopWorkspace writes at as the workspace stop of the live Bot
// declaration id on g, its next generation, which has the place end the
// bot's task in hand and stop its workspace until a start (PAUSE-1). A
// bot that is stopped already is answered as it is held. A stop in the
// second of the start before it holds: the later word is the stop, and
// equal times read as one (PAUSE-1).
func StopWorkspace(ctx context.Context, declarations DeclarationStore, releases DefinitionsReleases, g grn.GRN,
	id string, at time.Time,
) (Declaration, error) {
	held, err := heldBot(ctx, declarations, g, id)
	if err != nil {
		return Declaration{}, err
	}
	spec, err := pauseOf(held)
	if err != nil {
		return Declaration{}, err
	}
	if spec.Paused() {
		return held, nil
	}
	if start := spec.WorkspaceStart; start != nil && at.Before(start.Time) {
		at = start.Time
	}
	return writeWord(ctx, declarations, releases, stopNeed, held, workspaceStopField, at)
}

// WorkspacePaused reports whether someone stopped the live Bot
// declaration id on g and nobody started it since.
func WorkspacePaused(ctx context.Context, declarations DeclarationStore, g grn.GRN, id string) (bool, error) {
	held, err := heldBot(ctx, declarations, g, id)
	if err != nil {
		return false, err
	}
	spec, err := pauseOf(held)
	if err != nil {
		return false, err
	}
	return spec.Paused(), nil
}

// pauseOf reads the stop and the start d's object holds.
func pauseOf(d Declaration) (*botv1.BotSpec, error) {
	var parsed struct {
		Spec struct {
			WorkspaceStart *metav1.Time `json:"workspaceStart"`
			WorkspaceStop  *metav1.Time `json:"workspaceStop"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(d.Object.JSON(), &parsed); err != nil {
		return nil, errorx.Wrap(err, "decode a declared bot", errorx.KindInternal)
	}
	return &botv1.BotSpec{WorkspaceStart: parsed.Spec.WorkspaceStart, WorkspaceStop: parsed.Spec.WorkspaceStop}, nil
}
