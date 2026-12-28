# Contributing

## Choosing the kind

An experiment is about a **defect** if you can name the correct behavior and a
version breaks it. It is an **observation** if versions may differ and none of
them is wrong. A tracker number does not decide this: a defect can be
unreported, and an observation can have related entries.

Both kinds live in `<service>/<case>/`, and `experiment.json` has either
`defects` or `observe`. When an observed behavior turns out to be a defect,
replace `observe` and keep the directory, so that its name and records stay.

## Adding an experiment

Add `<service>/<case>/`, where the service is `cephfs`, `mgr`, `mon`, `rbd` or
`rgw`, with a test, `experiment.json`, a manual and the recorded results.

### The test

- The native test starts with `image := experiment.Image(t)` and runs every
  Ceph container from that image. If one component must stay on a fixed
  version, the manual names it and says why.
- A failed setup, condition, control or trigger fails the test. An observation
  that could not be made is a failure too, never an absent symptom.
- After everything held, `experiment.Report` prints one result per
  independently evaluated defect. It takes the defect's name in
  `experiment.json` and the observed symptoms. An empty list means
  `NOT_REPRODUCED`. `experiment.ReportVariant` also names the variant.
- Derive the result from what was observed, never from the version.
- Put the judgement in a function that takes plain values and test it without
  Docker, including the observations it must refuse.
- Remove everything the test creates, also after a failure.
- `native_test.go` holds the native test, `judge_test.go` the judgement and
  `judge_cases_test.go` its tests without Docker. A small judgement can stay in
  `native_test.go`.

An observation calls `experiment.Observe` instead of `Report`, at least once,
after its controls held. Give each behavior a stable name and a short value
without sizes, times or generated names, so that runs can be compared.

### `experiment.json`

```json
{
  "title": "What the experiment compares",
  "timeout": "20m",
  "defects": [
    {
      "refs": [{"tracker": 12345}, {"tracker": 12346, "relation": "backport", "release": "squid"}],
      "versions": {"19.2.2": "before", "20.2.4": "affected"},
      "unavailable": {"fixed": "No release contains a correction."}
    }
  ]
}
```

- Each defect that is decided on its own is an entry. Several entries need a
  `name` and a `title` each.
- `refs` holds the Ceph tracker numbers. An entry without a `relation` reports
  the defect itself. The others are `duplicate`, `backport`, `introduced-by`
  and `related`. A defect that no entry reports says why in `untracked`.
- `versions` gives the status of each version for this defect. `before` is a
  version from before the defect was introduced, `affected` has it and `fixed`
  contains the correction. Each status needs a version or a reason in
  `unavailable`.
- An `affected` version must give `REPRODUCED` and the others
  `NOT_REPRODUCED`. If a passing run can leave the defect undecided,
  `optional` says why.
- Prefer the versions next to the boundary: the last one before the defect,
  the first one with it and the first one with the correction. List several
  release series when the defect spans them.
- List a version only after it gave the required result in a native run. Runs
  use the official `quay.io/ceph/ceph:v<version>` image, so that the comparison
  changes nothing but the Ceph version.
- `variants` names the setups, such as `bridge` and `host`, that must each
  decide every defect.
- An observation lists its versions in `observe` instead of `defects`. Its
  `refs` are optional.
- After changing a title, a tracker number or the kind, run
  `go run ./cmd/experiment index > EXPERIMENTS.md`.

### `results.jsonl`

`go run ./cmd/experiment run -record` writes this file. Commit the runs that the
statuses in `experiment.json` rest on. Lines are only appended, never edited or
removed, also when a later run disagrees. When a record contradicts a status,
find out why before changing either.

### The manual

`README.md` has these sections, in this order:

- `Defect`, or `Behavior` for an observation: the mechanism and the versions it
  affects.
- `Procedure`: the command, host requirements, setup, trigger and controls.
- `Result`: what each result means here and what fails the run.
- `Not covered`, if a reader could expect more than the test checks.

Describe the current experiment. Do not keep measured results, run times or
history in it; results belong to `results.jsonl`.

## Shared helpers

A helper that one experiment uses stays in its directory. When a second one
needs it, move it to `internal/harness`.

The `internal` packages of ceph-testcontainers-go cannot be imported: use its
public API or port the part that is needed.

## References to Ceph

Describe a defect by its mechanism and affected releases. Cite sources as a tag
and a path, with a link to the file if useful, and a tracker as plain text, for
example `Ceph Tracker 75480`. Do not link upstream pull requests, issues or
trackers, because GitHub adds a back-reference to them.

## Checks

```sh
gofmt -l .
go vet ./...
go test ./...
go mod tidy -diff
```

Run a changed experiment on all its versions with `-record` and commit the
records.
