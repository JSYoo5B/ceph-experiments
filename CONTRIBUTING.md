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
`rbd` or `rgw`, with a test, its fixture in `setup.yaml`, `experiment.json` and
a manual. The `Experiment` workflow adds the recorded results.

### The test

`experiment_test.go` is the only file that a reader needs to understand the
experiment. It shows what is compared and what happens in each case, and
nothing else:

```go
type uploadCase struct {
	stopHeadOSD  bool
	uploadStatus int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestUpload uploads an object while the OSD with the heads of the bucket runs or not.
func TestUpload(t *testing.T) {
	for name, c := range map[string]uploadCase{
		"the head OSD keeps running": {
			stopHeadOSD: false, uploadStatus: http.StatusOK,
			reproducesOnAffected: false,
		},
		"the head OSD stops until the upload times out": {
			stopHeadOSD: true, uploadStatus: http.StatusRequestTimeout,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUpload(t, c) })
	}
}

func testUpload(t *testing.T, c uploadCase) {
	// Given a bucket whose heads and data are on different OSDs.
	...

	// When the object is uploaded.
	...

	// Then the object is intact. The defect is reproduced if its data is missing.
	got := read(lab, "object")
	if !c.reproducesOnAffected {
		requireIntact(t, got)
		return
	}
	switch got {
	case dataMissing:
		lab.Reproduced("the object is there, but its data is missing")
	case intact:
		lab.NotReproduced()
	default:
		t.Fatalf("the object neither is intact nor lacks only its data: %+v", got)
	}
}
```

- **Blocks**: a given, a when and a then, each with a comment that says what it
  establishes. Do not reduce a block to one call that hides its steps. Move
  only the long steps to helpers named after what they do.
- **Given**: `harness.Start` creates the clusters that `setup.yaml` describes,
  from the image under test, and removes them when the test ends. The
  preparation and the controls that must hold first follow. If one component
  must stay on a fixed version, the manual names it and says why.
- **When**: only the operation that causes the defect. Values that decide the
  result, such as sizes, offsets, options, flags and the order of steps, stay
  visible here and not in a helper.
- **Then**: the comparison of what was observed. `lab.Reproduced` takes the
  symptom as a fixed sentence, and `lab.NotReproduced` nothing. Any other
  observation fails the test.
- **Table**: only if the experiment compares a normal request with one that
  triggers the defect on the same version. It is a `map[string]struct` in a
  function that does nothing else, and the test takes the case as its argument.
  A single sequence has no table. A control reports no result. If several cases
  can show the defect, all of them must give the same result: the runner fails a
  run with both and does not record it.
- **Cluster**: each case starts its own. Cases may share one to save time if
  none can change the result of another, such as with a directory or a bucket
  each. A comment says why. A case that stops a daemon or changes the options of
  the cluster has its own.

A result comes from what was observed, never from the version. A failed setup,
condition, control or trigger fails the test, and so does an observation that
could not be made. It is never an absent symptom. Remove everything the test
creates, also after a failure. Write plain Go without a test framework.

`harness.OnNetwork` selects the network and names the variant. Each variant has a
test function of one line that calls the common one. `lab.In(t)` binds the lab to
a subtest.

An experiment of the kind observation calls `lab.Observe` in its then block, at
least once and after its controls held. Give each behavior a stable name and a
short value without sizes, times or generated names, so that runs can be
compared.

| File | Contents |
| --- | --- |
| `experiment_test.go` | The table, if there is one, and the given, when and then |
| `helpers.go` | The steps. Split it by what they are about, such as `helpers_osd.go` and `helpers_s3.go`, if there are several subjects |
| `helpers_test.go` | Tests without Docker of helpers that parse or compute something. Other helpers need none |
| `*.py` | Programs that run in a container, embedded with `go:embed` |
| `setup.yaml` | The clusters and how they are connected |

### Python

Write a step in Go with the commands of Ceph if they can do it. Python is for
what they cannot, such as a call of a library or several clients in one process.

- One program does one step, and Go keeps the order of the steps. If the steps
  must share a process, the comment of the when block lists them with numbers,
  and the program has the same numbers.
- The program takes the values of the case as arguments and prints what it
  observed. Go compares it.
- It runs with the Python of the images. Quincy before 17.2.8 and Reef before
  18.2.4 have Python 3.6, which does not know `:=` or `capture_output`.
- The name says what the program does, such as
  `send_group_snapshot_record.py`, not `probe.py`.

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

- An experiment is about one defect. Defects with different tracker reports are
  different experiments, also when the same setup can show both. Several entries,
  each with a `name` and a `title`, are only for a report with several parts that
  are decided on their own. `lab.Defect(name)` reports one of them.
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
- List a version only after it gave the required result in a run, on your engine
  or with the `Experiment` workflow on your branch. Runs
  use the official `quay.io/ceph/ceph:v<version>` image, so that the comparison
  changes nothing but the Ceph version.
- `variants` names the setups, such as `bridge` and `host`, that must each
  decide every defect.
- An observation lists its versions in `observe` instead of `defects`. Its
  `refs` are optional.

### `results.jsonl`

The `Experiment` workflow writes this file on the branch that it runs on, and
`INDEX.md` on `main`. Do not change them yourself, except to move the file with
its experiment. Lines are only appended, never edited or removed, also when a
later run disagrees. `INDEX.md` shows a result that contradicts a status as
`unexpected`. Find out why before changing either.

If GitHub reports a conflict in this file because `main` has new records of the
same experiment, merge `main` into your branch. Git then keeps the lines of both
sides, as `.gitattributes` says.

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

`internal/harness` has only what is hard about building the environment, and what
runs a command or a request in it and returns the result, such as signing an S3
request. That a second experiment could use it is not enough. Remove a
helper that nothing uses any more.

These never go there:

- triggers, conditions, controls and other steps of a scenario
- payloads, and judgements about a Ceph component. If ceph-testcontainers-go lacks an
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

Before the merge, run a changed experiment on one version that has the defect
and one that does not, on your engine or with the workflow on your branch. A new
experiment runs on all its versions. After the merge the workflow runs the
versions of every changed experiment that have no record of its present code. The
records of a run on your branch count if the merge keeps its commits and the
code of the experiment does not change after the run.
