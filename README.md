# ceph-experiments

Reproducible experiments for Ceph bugs, behavioral differences, and fix
verification across releases.

An experiment runs the same test on a real Ceph cluster of several versions.
There are two kinds:

| Kind | Question | Result |
| --- | --- | --- |
| Defect | Which versions have this defect? It runs on a version from **before** the defect, an **affected** one and a **fixed** one. | `REPRODUCED` or `NOT_REPRODUCED`, compared with what the version must give |
| Observation | How does this version behave? No version is wrong for behaving differently. | The observed behavior, compared with the recorded one |

[INDEX.md](INDEX.md) lists them. This repository is a workbench, not a library.
It has no releases and no stable API.

## Layout

| Path | Contents |
| --- | --- |
| `<service>/<case>/` | One experiment: its manual (`README.md`), its defects or observed versions with their tracker numbers (`experiment.json`), its recorded runs (`results.jsonl`), its clusters and their connections (`setup.yaml`) and its test |
| `experiment` | The script that finds, runs and records experiments. It runs `cmd/experiment` with `go run`, so there is nothing to build or install |
| `cmd/experiment` | Its source |
| `INDEX.md` | All experiments. The `Experiment` workflow writes it |
| `internal/experiment` | The contract between a test and the runner: image selection, result lines, `experiment.json` and its records |
| `internal/harness` | Starts what `setup.yaml` describes, and the few helpers that keep the tests readable |

`experiment_test.go` states the experiment: **given** this cluster, **when** this
happens, **then** the version shows the defect or not. The steps are in the
`helpers*.go` next to it.

Clusters, gateways and clients come from
[ceph-testcontainers-go](https://github.com/JSYoo5B/ceph-testcontainers-go).

## Finding an experiment

[INDEX.md](INDEX.md) has every experiment with its Ceph tracker numbers, the
versions with and without the defect and how many of them gave the expected
result. `list` selects by any of them:

```sh
./experiment list -tracker 75480
./experiment list -version 20.2.6 -status affected
./experiment list -service rbd
./experiment list -kind observation
```

One defect can have several tracker numbers, such as one for each backport, and
one number can cover several defects. The name of an experiment, not the
number, identifies it.

A version that is not listed in `experiment.json` has no known status. It is
unknown, not unaffected. For such a version `list -version` shows the results
that were recorded for it or, without any, the closest listed or recorded
versions of the same release series:

```text
NO STATUS FOR 19.2.7             TRACKER                  CLOSEST
rbd/trash_purge_timezone         80938                    affected 19.2.5, affected 19.2.8
rgw/lifecycle_expiration_header  77564,78565,78567,78566  affected 19.2.5, nothing later
```

This is a hint. To know, run the experiment on the version:

```sh
./experiment run -version 19.2.7 rbd/trash_purge_timezone
```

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
runner, the manifests and the helpers, and skips the native tests.

### On GitHub

The `Experiment` workflow gives each experiment its own runner, so that all of
them finish in the time of the slowest. After a push to `main` it runs the
experiments whose code the push changed, and the versions that it added to an
`experiment.json`. It leaves out a version that already has a record of the same
code. It adds the new records to `results.jsonl`, updates [INDEX.md](INDEX.md)
and commits both to `main`. That commit starts no further run.

The same workflow takes the arguments of `run`. On another branch it commits
only `results.jsonl`, to that branch. The merge brings the records to `main`,
which then does not run these versions again. If the branch has an open pull
request, somebody has to approve the `Check` run of that commit, because a bot
pushed it:

```sh
gh workflow run Experiment -f args=-pending
gh workflow run Experiment -f args='-service rbd -version 20.2.7'
gh workflow run Experiment --ref my-branch -f args='rgw/empty_sse_header'
```

`-pending` selects every version without a record of the present code, such as
after a runner failed. The code of an experiment is everything in its directory
except `README.md`, `experiment.json` and `results.jsonl`. A change of
`internal/harness` starts nothing, so run the experiments that it affects.

A record has the result and symptoms of every defect or the observations, the
image digest, the commit, the architecture, the kernel and the Docker version.
Only passing runs are recorded, also when the result is not the required one.
`experiment.json` says what a version must give, and `results.jsonl` says what
was seen. `report` prints the records with the filters of `list`:

```sh
./experiment report -tracker 75480
```

For a defect, a version that has only records shows as `unknown`.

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
