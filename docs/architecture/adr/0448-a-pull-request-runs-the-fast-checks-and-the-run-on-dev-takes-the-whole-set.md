# ADR 0448: A pull request runs the fast checks, and the run on `dev` takes the whole set

> Status: superseded by ADR-0488
> Date: 2026-12-27

## Context

Every pull request ran every check its change reached, the slow ones
included, and waited for the slowest before it could merge. The owner
decided (`garamsh/discussions#10`, section 5) that a pull request waits
for the fast checks alone and the whole set runs after the merge,
without a test being removed.

A failure found after a merge costs more than one found before it: it is
on `dev`, and where one run covers several merges it has several
suspects. Some changes cannot afford that.

## Decision

- **Before the merge** a pull request runs the lint, format, test and
  build of the parts its change reaches, and merges once they pass.
- **After the merge** a push to `dev` runs the whole set, the slow
  checks included: the platform's `integration` and `policy-service`
  suites and every suite that runs this repository's images. One run
  proceeds and at most one waits, so merges close together share a run.
- **A sensitive change passes the slow checks before the merge**, those
  of the parts it reaches and no other: a change to logins, permissions,
  secrets or sealing, one that removes or moves data, one hard to take
  back once shipped, one to isolation, and one to the CI or release
  workflows. `tooling/ci/affected.sh` selects these by path, the
  `full-ci` label selects what no path catches, and a doubtful path is
  counted in. Screen code is out unless it draws what came from
  elsewhere.
- **Every part is checked** on a push to `dev`, on a run by hand and on
  a promotion into `main`, and nowhere else.
- **A release and a tag come only from a commit the whole set passed
  on.** A release publishes no image unless `ci.yml` passed the tagged
  commit in a push to `dev` or a run by hand.
- **The repository's lead watches the runs on `dev`.** A failure there
  is fixed, or what caused it reverted, before new work on the part it
  broke.

## Consequences

- An ordinary pull request no longer waits for the slow checks, and a
  failure only they see shows on `dev` after the merge.
- A commit that shared a run has none of its own, so tagging it takes a
  run by hand first.
- The path list is kept by hand: a new sensitive area under a name it
  does not match waits for `dev` until someone adds it or sets the
  label.

## Signs the decision was wrong

`dev` stays red across several merges with no one able to name the
change that broke it, or a failure in a change to a login, a permission,
a secret or stored data is first seen on `dev`. A label that is set on
most pull requests would say the same of the path list in the other
direction.
