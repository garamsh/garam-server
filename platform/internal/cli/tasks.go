package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// newTasksCommand is what an operator does about the move of tasks
// (ADR-0467 decisions 18 to 20).
func newTasksCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "tasks", Short: "Show the move of tasks out of the Cowork, and take it back"}
	status := &cobra.Command{
		Use:   "status",
		Short: "List the organizations not moved yet, and the pages that did not open",
		Args:  cobra.NoArgs,
		RunE:  withCowork(tasksStatus),
	}
	var lose bool
	back := &cobra.Command{
		Use:   "back",
		Short: "Take the move back, before going back a release",
		Long: "Delete what the move made, and let the release before write " +
			"tasks where it kept them.\n\n" +
			"Stop every `garam serve api` first: one that runs moves them " +
			"again.\n\n" +
			"Where a task or a page was made or changed since the move it " +
			"refuses and says how many, as that would be lost. " +
			"--lose-changes does it all the same.",
		Args: cobra.NoArgs,
		RunE: withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			return tasksBack(ctx, out, store, lose)
		}),
	}
	back.Flags().BoolVar(&lose, "lose-changes", false, "lose what was made or changed since the move")
	leave := &cobra.Command{
		Use:   "leave <organization> <page>",
		Short: "Let a page that does not open go, so that the old tables can be dropped",
		Args:  cobra.ExactArgs(2),
	}
	leave.RunE = func(c *cobra.Command, args []string) error {
		org, err := grn.Parse(args[0])
		if err != nil {
			return errorx.Wrap(err, "the organization's GRN", errorx.KindInvalidArgument)
		}
		return withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			left, err := taskpg.New(store.Scoped(seal.Tasks)).Leave(ctx, org, args[1])
			if err != nil {
				return err
			}
			if !left {
				return errorx.New(errorx.KindNotFound, "that page is not listed as one that did not open")
			}
			_, err = fmt.Fprintf(out, "let %s of %s go\n", args[1], org)
			return err
		})(c, args)
	}
	pass := &cobra.Command{
		Use:   "pass <organization>",
		Short: "Move an organization held for its rules, once its owner wrote the rules of tasks",
		Long: "Have the move take one organization whose rules forbid documents on more " +
			"than a page. No rule of tasks is written for them: its owner writes " +
			"those first. Each organization is named by itself.",
		Args: cobra.ExactArgs(1),
	}
	pass.RunE = func(c *cobra.Command, args []string) error {
		org, err := grn.Parse(args[0])
		if err != nil {
			return errorx.Wrap(err, "the organization's GRN", errorx.KindInvalidArgument)
		}
		return withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			passed, err := taskpg.New(store.Scoped(seal.Tasks)).Pass(ctx, org)
			if err != nil {
				return err
			}
			if !passed {
				return errorx.New(errorx.KindNotFound, "that organization is not held for its rules")
			}
			_, err = fmt.Fprintf(out, "%s is moved at the next turn\n", org)
			return err
		})(c, args)
	}
	cmd.AddCommand(status, back, leave, pass)
	return cmd
}

func tasksStatus(ctx context.Context, out io.Writer, store *documentpg.Store) error {
	tasks := taskpg.New(store.Scoped(seal.Tasks))
	orgs, err := tasks.Unmoved(ctx)
	if err != nil {
		return err
	}
	for _, org := range orgs {
		line := "not moved: %s\n"
		waits, err := store.WaitingTasks(ctx, org)
		if err != nil {
			return err
		}
		if waits {
			line = "waiting: %s (holds tasks of before; moves once GARAM_TASKS_MOVE is on)\n"
		}
		if _, err := fmt.Fprintf(out, line, org); err != nil {
			return err
		}
	}
	forbidden, err := tasks.Forbidden(ctx)
	if err != nil {
		return err
	}
	for _, f := range forbidden {
		if _, err := fmt.Fprintf(out, "held for its rules: %s %q\n", f.Org, f.Rules); err != nil {
			return err
		}
	}
	unopened, err := tasks.UnopenedPages(ctx)
	if err != nil {
		return err
	}
	for _, u := range unopened {
		if _, err := fmt.Fprintf(out, "did not open: %s %s\n", u.Org, u.Page); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "%d organizations not moved, %d pages did not open\n", len(orgs), len(unopened))
	return err
}

func tasksBack(ctx context.Context, out io.Writer, store *documentpg.Store, lose bool) error {
	pages, err := store.TaskPagesChanged(ctx)
	if err != nil {
		return err
	}
	err = taskpg.New(store.Scoped(seal.Tasks)).Back(ctx, pages, lose, store.ForgetEvents)
	var changed taskpg.ChangedError
	if errors.As(err, &changed) {
		return errorx.Wrap(err, "nothing is taken back; --lose-changes does it all the same", errorx.KindFailedPrecondition)
	}
	if err != nil {
		return err
	}
	if err := store.ForgetTaskPageChanges(ctx); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "the move is taken back; deploy the release before")
	return err
}
