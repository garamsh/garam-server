# ADR 0488: The merge queue runs the whole set once, on the commit that lands

> Status: accepted
> Date: 2027-01-01

## Context

ADR 0448 leaves the slow checks to the run on `dev` after the merge, and
has a pull request on a sensitive path run those it reaches before it.
ADR 0469 adds the browser suites for a change to a screen. Most of this
repository's changes are on one of those paths, so most pull requests
ran nearly everything, and ran it again on every push. Over 14 hours in
which 40 pull requests merged, the slow checks of pull requests took
about 6,500 runner minutes, their fast checks 1,400 and the runs on `dev`
1,850; one run of the whole set takes about 98. The runners are shared,
and every check waited for one.

GitHub's merge queue builds the commit a pull request would become on
`dev`, over those queued before it, runs the checks on that commit and
moves `dev` to it when they pass.

This supersedes ADR 0448 and ADR 0469. It leaves ADR 0459's rule that
every fast gate runs on every pull request, and its table of the paths
that reach a suite.

## Decision

- **A pull request runs every module's fast gate and nothing slower**,
  whatever it changes. Every suite and every image build is slow. The
  `full-ci` label runs those the change reaches on the pull request too.
- **The merge queue runs the whole set on the commit that will land.** A
  change to `docs/` alone runs there the gates of the modules that read
  it. `ci-ok` is the one check that lets a pull request into the queue
  and merges it.
- **A push to `dev` runs nothing the queue has passed.** A push no queue
  read runs the whole set, as before.
- **No path is named sensitive.** Every change passes the whole set
  before it lands, so the list and its test are gone.
- **A release and a tag come only from a commit the whole set passed
  on**: in `dev`'s merge queue, in a push to `dev`, or by hand, in a run
  that selected every module. No other queue, branch or event counts.
- **`cache.yml` writes the image layers** the runs on `dev` used to
  write, since a cache the queue writes is read by no other run.
- **A promotion into `main` is unchanged**: a pull request that runs
  every module.

## Consequences

- A slow check's failure is first seen in the queue. The pull request is
  dropped, and the queue builds those behind it again without it.
- Each change is read with what lands before it, so a pull request need
  not be brought up to date, and every commit of `dev` but those of
  `docs/` alone has a run of the whole set of its own.
- The queue runs the whole set once for each pull request. It does not
  combine several into one run.
- A change waits in the queue for the whole set before it lands, where an
  ordinary one used to land on its fast gates.

## Rejected

- **A shorter list of sensitive paths.** It would leave more changes to
  be read only after they land, and the run on every push would stay.
- **No run for a push to `dev`.** A push that went around the queue would
  then be read by nothing.

## Signs the decision was wrong

Pull requests are dropped from the queue often enough that those behind
them are built again most of the time, the wait in the queue holds up
work that depends on the merge, or `full-ci` is set on most pull
requests.
