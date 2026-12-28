# ceph-experiments

Reproducible experiments for Ceph bugs, behavioral differences, and fix
verification across releases.

An experiment runs the same test on a real Ceph cluster of several versions.
There are two kinds:

| Kind | Question | Result |
| --- | --- | --- |
| Defect | Which versions have this defect? It runs on a version from **before** the defect, an **affected** one and a **fixed** one. | `REPRODUCED` or `NOT_REPRODUCED`, compared with what the version must give |
| Observation | How does this version behave? No version is wrong for behaving differently. | The observed behavior, compared with the recorded one |

[EXPERIMENTS.md](EXPERIMENTS.md) lists them. This repository is a workbench, not
a library. It has no releases and no stable API.

## Layout

| Path | Contents |
| --- | --- |
| `<service>/<case>/` | One experiment: its manual (`README.md`), its defects or observed versions with their tracker numbers (`experiment.json`), its recorded runs (`results.jsonl`), its fixture (`setup.json` and, for Ceph options, `ceph.conf`) and its test |
| `experiment` | The script that finds, runs and records experiments. It runs `cmd/experiment` with `go run`, so there is nothing to build or install |
| `cmd/experiment` | Its source |
| `internal/experiment` | The contract between a test and the runner: image selection, result lines, `experiment.json` and its index |
| `internal/harness` | Starts the fixture of an experiment, and the helpers that several experiments share |

The test function of an experiment (`native_test.go`) states the experiment:
**given** this cluster, **when** this happens, **then** the version shows the
defect or not.

Clusters, gateways and clients come from
[ceph-testcontainers-go](https://github.com/JSYoo5B/ceph-testcontainers-go).

## Finding an experiment

Each defect of an experiment is related to its Ceph tracker numbers and to the
versions it was run on. `list` selects by any of them:

```sh
./experiment list -tracker 75480
./experiment list -version 20.2.6 -status affected
./experiment list -service rbd
./experiment list -kind observation
```

One defect can have several tracker numbers, such as one for each backport, and
one number can cover several defects. The name of an experiment, not the
number, identifies it. A version that is not listed was not run. It is
unknown, not unaffected.

## Running an experiment

Native runs need Go 1.26 or later and a Docker engine. Run one `go test` or
runner process at a time on an engine. From the repository root:

```sh
./experiment run rgw/empty_sse_header
```

`run` goes through every version in `experiment.json`, prints a Markdown table
and exits with an error unless every defect gave its required result. An
observation is compared with the last record of the same version or, without
one, of the closest earlier version, and a difference does not fail the run.
`run` takes the same filters as `list`:

```sh
./experiment run -status fixed rgw/empty_sse_header
./experiment run -tracker 75480 -version 19.2.7
```

A version that `experiment.json` does not list yet, such as a new patch
release, is run without judging its result. So is any image reference given
with `-image`, including a local build with a candidate fix:

```sh
./experiment run -service rbd -version 20.2.7
./experiment run -image quay.io/ceph/ceph:v21.2.0 rgw/empty_sse_header
```

`-n` prints what would run. `go test ./...` needs no Docker: it checks the
runner, the manifests and each experiment's judgement, and skips the native
tests.

### Recording results

`run -record` appends each passing run to the experiment's `results.jsonl`: the
result and symptoms of every defect or the observations, the image digest, the
commit, the architecture, the kernel and the Docker version. It needs a commit without
local changes. `report` prints what was recorded for each defect and version,
with the same filters:

```sh
./experiment run -record rgw/empty_sse_header
./experiment report -tracker 75480
```

`experiment.json` says what a version must give, and `results.jsonl` says what
was seen. For a defect, a version that has only records shows as `unknown`.

### On GitHub

The `Experiment` workflow takes the same arguments and gives each selected
experiment its own runner:

```sh
gh workflow run Experiment -f args='-service rbd -version 20.2.7'
```

It records its runs. `import` downloads them with `gh`, adds the ones that are not
in the repository yet and leaves the commit to you:

```sh
./experiment import 1234567890
```

## Reading a result

| Outcome | Meaning |
| --- | --- |
| `REPRODUCED` | Every condition and control held, and the documented symptom occurred. |
| `NOT_REPRODUCED` | Every condition and control held, and the symptom did not occur. |
| An observation, such as `key after bucket deletion: retained` | Every condition and control held, and the version behaved like this. |
| The test fails | A condition, control or trigger did not hold. The run says nothing about the version. |

The test passes for either result. Whether a result is right depends on the
version, so the runner decides it from `experiment.json`.

To add an experiment, see [CONTRIBUTING.md](CONTRIBUTING.md).
