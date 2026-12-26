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
| `experiments/<service>_<case>/` | One experiment: its manual (`README.md`), its versions and required results (`versions.json`) and its test |
| `cmd/experiment` | The runner that lists experiments and compares versions |
| `internal/experiment` | The contract between a test and the runner: image selection, result lines, `versions.json` |
| `internal/harness` | Fixture helpers that several experiments share |

Clusters, gateways and clients come from
[ceph-testcontainers-go](https://github.com/JSYoo5B/ceph-testcontainers-go).

The repository holds what is needed to run an experiment and to understand it.
The record of a run (measured results, attempts and interpretation) belongs to
the experiment's issue.

## Running an experiment

Native runs need Go 1.26 or later and a Docker engine. Run one `go test` or
runner process at a time on an engine. From the repository root:

```sh
go run ./cmd/experiment list
go run ./cmd/experiment run rgw_empty_sse_header
```

`run` goes through every version in `versions.json`, prints a Markdown table
for the experiment's issue and exits with an error unless every version gave
its required result. To narrow or extend it:

```sh
go run ./cmd/experiment run -role fixed rgw_empty_sse_header
go run ./cmd/experiment run -image quay.io/ceph/ceph:v21.2.0 rgw_empty_sse_header
```

`-image` accepts any image reference, including a local build with a candidate
fix. Its result is printed and not judged.

`go test ./...` needs no Docker: it checks the runner, the manifests and each
experiment's judgement, and skips the native tests.

The `Experiment` workflow runs the same command on demand:

```sh
gh workflow run Experiment -f name=rgw_empty_sse_header
```

## Reading a result

| Outcome | Meaning |
| --- | --- |
| `REPRODUCED` | Every condition and control held, and the documented symptom occurred. |
| `NOT_REPRODUCED` | Every condition and control held, and the symptom did not occur. |
| The test fails | A condition, control or trigger did not hold. The run says nothing about the defect. |

The test passes for either result. Whether a result is right depends on the
version, so the runner decides it from `versions.json`.

To add an experiment, see [CONTRIBUTING.md](CONTRIBUTING.md).
