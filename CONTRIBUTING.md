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

Add `<service>/<case>/`, where the service is `cephfs`, `mgr`, `mon`, `osd`,
`rbd` or `rgw`, with a test, its fixture in `setup.yaml`, `experiment.json`, a
manual and the recorded results.

### The test

The test function reads as one sentence: on this cluster (given), doing this
(when) shows the defect or not (then). A reader should understand the
experiment from it alone.

```go
// removeMalformed removes schedules with malformed arguments and prints the
// exit codes by handler.
//
//go:embed remove_malformed.py
var removeMalformed string

// TestMalformedScheduleRemoval reports whether removing an RBD schedule with
// malformed arguments succeeds when there is no schedule.
func TestMalformedScheduleRemoval(t *testing.T) {
	// Given a cluster without trash purge and mirror snapshot schedules.
	lab := harness.Start(t)
	lab.Exec("ceph", "mgr", "module", "enable", "rbd_support")

	// When "schedule remove dummy" and "schedule remove 1d dummy" run without
	// a schedule and, as the control, with one.
	codes := harness.Decode[map[string][]int](t, lab.Python(removeMalformed))
	t.Logf("exit codes: %v", codes)

	// Then an affected version accepts them without a schedule instead of
	// returning EINVAL, which it returns with one.
	lab.Report(judge(codes))
}
```

- **Given**: `harness.Start` creates the clusters and connections that
  `setup.yaml` describes, from the image under test, and removes them when the
  test ends. If one component must stay on a fixed version, the manual names it
  and says why. The preparation and the controls that must hold first follow in
  short calls.
- **When**: only the operation that causes the defect. Values that decide the
  result, such as sizes, offsets, flags and the order of steps, stay visible in
  the code. The trigger is always code of the experiment, never a shared helper.
- **Then**: one judgement, passed to `Report`.

Long steps go into helpers named after what they establish, not into comments
that divide a long function. Write plain Go without a test framework.

The judgement is `func(observed ...) ([]string, error)` on plain values:

- It returns the observed symptoms. None means `NOT_REPRODUCED`.
- It returns an error if the observation is incomplete or fits neither outcome.
  `Report` then fails the test.
- It derives the result from what was observed, never from the version.
- Its tests run without Docker and include the observations it must refuse.

A failed setup, condition, control or trigger fails the test. An observation
that could not be made is a failure too, never an absent symptom. Remove
everything the test creates, also after a failure.

`lab.Defect(name).Report` reports one of several defects by its name in
`experiment.json`. `harness.OnNetwork` selects the network and names the
variant. `lab.In(t)` binds the lab to a subtest.

An experiment of the kind observation calls `lab.Observe` instead of `Report`,
at least once, after its controls held. Give each behavior a stable name and a
short value without sizes, times or generated names, so that runs can be
compared.

| File | Contents |
| --- | --- |
| `native_test.go` | The native test and its steps |
| `judge_test.go` | The judgement. A small one can stay in `native_test.go` |
| `judge_cases_test.go` | The tests of the judgement without Docker |
| `*.py` | Programs that run in a container, embedded with `go:embed`. A few lines can stay in the test |
| `setup.yaml` | The clusters and how they are connected |

### `setup.yaml`

`setup.yaml` is the topology: which clusters the experiment needs and how they
are connected. Its reader should know what stands on each side before opening
the test. `Start` creates exactly what it says and nothing else:

```yaml
timeout: 20m
clusters:
  source: {osds: 1}
  destination: {osds: 1}
# One zone per cluster. The source is the metadata master.
multisite:
  zonegroups:
    us: [source, destination]
```

An experiment on one cluster has `cluster` instead of named `clusters`:

```yaml
timeout: 15m
cluster:
  osds: 1
  replicas: 1
  min_size: 1
  pools:
    - name: example
      application: rbd
      pgs: 8
  ceph_options:
    osd:
      # Skip the benchmark that each new OSD runs at its start.
      osd_mclock_skip_benchmark: true
```

- `timeout` bounds the test without its cleanup and is shorter than the one in
  `experiment.json`.
- `clusters` names each cluster after its role. The test refers to one as
  `lab.On("source")`. Equal clusters can share a YAML anchor.
- `multisite` joins the clusters to an RGW realm. A zone has the name of its
  cluster, and `lab.Zone("source")` returns it with its gateway.
- `rbd_mirror` mirrors a pool `from` one cluster `to` another, with `two_way`
  also back. `lab.RBDMirror` has both sides.
- `gateway` starts an RGW gateway on a single cluster, with its storage classes.
- `s3_client` changes the S3 client. `internal/harness/setup.go` describes every
  field. Add one when an experiment needs it, not in advance.
- A value that decides the result belongs in the test. The exception is a
  condition that is part of the topology, such as the compression of a storage
  class. A comment in `setup.yaml` says what depends on it.
- What the test itself starts, such as a mirror whose daemons are the subject,
  is not in the file. A comment says so.
- `ceph_options` holds the Ceph options of the clusters by section, with RGW
  options under `client.admin`. An option that is itself the trigger stays in
  the test.

`go test ./...` refuses unknown or repeated keys and missing or invalid values.
Ceph ignores an option that it does not know, so `internal/harness/setup.go`
lists the accepted ones: add an option there before its first use. `Start` also
requires that the running cluster has the values.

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

### `results.jsonl`

`./experiment run -record` writes this file. Commit the runs that the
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

Write a helper in the experiment, also when another experiment has a similar
one. A reader should find the given, when and then in one directory.

Move a helper to `internal/harness` only if the flow of several tests would
clearly be hard to follow without it, such as signing an S3 request or a
multipart upload. That a second experiment could use it is not enough. Remove a
helper that nothing uses any more.

These never go there:

- triggers, conditions, controls and other steps of a scenario
- judgements about a Ceph component. If ceph-testcontainers-go lacks an
  operation or an observation, improve it there.

The `internal` packages of ceph-testcontainers-go cannot be imported: use its
public API or port the part that is needed into the experiment.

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
