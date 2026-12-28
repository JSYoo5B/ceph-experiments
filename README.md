# ceph-experiments

Reproducible experiments for Ceph bugs, behavioral differences, and fix
verification across releases.

An experiment reproduces one upstream defect on a real Ceph cluster and shows
where it starts and ends: it runs the same test on a version from **before**
the defect, on an **affected** version and on a **fixed** one, and checks that
only the affected version reproduces it. This repository is a workbench, not a
library. It has no releases and no stable API.

## Layout

| Path | Contents |
| --- | --- |
| `<service>/<case>/` | One experiment: its manual (`README.md`), its defects, tracker numbers and versions (`experiment.json`) and its test |
| `cmd/experiment` | The command that finds experiments and compares versions |
| `internal/experiment` | The contract between a test and the runner: image selection, result lines, `experiment.json` and its index |
| `internal/harness` | Fixture helpers that several experiments share |

Clusters, gateways and clients come from
[ceph-testcontainers-go](https://github.com/JSYoo5B/ceph-testcontainers-go).

The repository holds what is needed to run an experiment and to understand it.
The record of a run (measured results, attempts and interpretation) belongs to
the experiment's issue.

## Finding an experiment

Each defect of an experiment is related to its Ceph tracker numbers and to the
versions it was run on. `list` selects by any of them:

```sh
go run ./cmd/experiment list -tracker 75480
go run ./cmd/experiment list -version 20.2.6 -status affected
go run ./cmd/experiment list -service rbd
```

One defect can have several tracker numbers, such as one for each backport, and
one number can cover several defects. The name of an experiment, not the
number, identifies it. A version that is not listed was not run. It is
unknown, not unaffected.

## Running an experiment

Native runs need Go 1.26 or later and a Docker engine. Run one `go test` or
runner process at a time on an engine. From the repository root:

```sh
go run ./cmd/experiment run rgw/empty_sse_header
```

`run` goes through every version in `experiment.json`, prints a Markdown table
and exits with an error unless every version gave its required result. It takes
the same filters as `list`:

```sh
go run ./cmd/experiment run -status fixed rgw/empty_sse_header
go run ./cmd/experiment run -tracker 75480 -version 19.2.7
```

A version that `experiment.json` does not list yet, such as a new patch
release, is run without judging its result. So is any image reference given
with `-image`, including a local build with a candidate fix:

```sh
go run ./cmd/experiment run -service rbd -version 20.2.7
go run ./cmd/experiment run -image quay.io/ceph/ceph:v21.2.0 rgw/empty_sse_header
```

`-n` prints what would run. `go test ./...` needs no Docker: it checks the
runner, the manifests and each experiment's judgement, and skips the native
tests.

The `Experiment` workflow takes the same arguments and gives each selected
experiment its own runner:

```sh
gh workflow run Experiment -f args='-service rbd -version 20.2.7'
```

## Reading a result

| Outcome | Meaning |
| --- | --- |
| `REPRODUCED` | Every condition and control held, and the documented symptom occurred. |
| `NOT_REPRODUCED` | Every condition and control held, and the symptom did not occur. |
| The test fails | A condition, control or trigger did not hold. The run says nothing about the defect. |

The test passes for either result. Whether a result is right depends on the
version, so the runner decides it from `experiment.json`.

To add an experiment, see [CONTRIBUTING.md](CONTRIBUTING.md).
