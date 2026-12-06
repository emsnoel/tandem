package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/emsnoel/tandem/internal/artifact"
	"github.com/emsnoel/tandem/internal/controller"
	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/state"
)

const stateResumeAcceptedUse = "usage: tandem state resume-accepted --plan FILE [--from latest|RUN] [--root DIR] [--state-home DIR]"

// cmdStateResumeAccepted prints the comma-separated task IDs already accepted
// by the archived run that a --resume handoff would carry over. Prints nothing
// and exits 0 when no matching archived run or accepted tasks exist.
func cmdStateResumeAccepted(args []string) int {
	fs := flag.NewFlagSet("state resume-accepted", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var f stateFlags
	f.register(fs)
	planPath := fs.String("plan", "", "path to the plan file")
	from := fs.String("from", controller.ResumeLatest, "archived run to inspect: latest, or a run id")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *planPath == "" {
		fmt.Fprintln(os.Stderr, stateResumeAcceptedUse)
		return exitcode.Usage
	}
	cwd, err := f.cwd()
	if err != nil {
		return fail(err)
	}
	file, err := controller.ReadPlanFile(*planPath)
	if err != nil {
		return fail(err)
	}
	id, bound, err := state.LookupIdentity(cwd, f.home)
	if err != nil {
		return fail(err)
	}
	if !bound {
		return exitcode.OK
	}
	ctx := context.Background()
	s, err := state.OpenReadOnly(ctx, id.StateRoot)
	if errors.Is(err, state.ErrNoStore) {
		return exitcode.OK
	}
	if err != nil {
		return fail(err)
	}
	defer s.Close()

	if *from == "" {
		*from = controller.ResumeLatest
	}
	art, err := artifact.Open(id.StateRoot)
	if err != nil {
		return fail(err)
	}
	accepted, err := controller.ResumeAccepted(ctx, s, art, *from, file)
	if err != nil {
		return fail(err)
	}
	if len(accepted) > 0 {
		fmt.Println(strings.Join(accepted, ","))
	}
	return exitcode.OK
}
