# Contributing

## Adding an experiment

Open an issue for the experiment first. It holds the evidence: known affected
and fixed versions, measured results and open questions. Then add
`experiments/<service>_<case>/`, where the service is `cephfs`, `mgr`, `mon`,
`rbd` or `rgw`, with three parts.

### The test

- The native test starts with `image := experiment.Image(t)` and runs every
  Ceph container from that image. If one component must stay on a fixed
  version, the manual names it and says why.
- A failed setup, condition, control or trigger fails the test. An observation
  that could not be made is a failure too, never an absent symptom.
- After everything held, `experiment.Report` prints one result per
  independently evaluated defect. It takes the observed symptoms, and an empty
  list means `NOT_REPRODUCED`. The name is the directory, followed by
  `/<defect>` when there are several.
- Derive the result from what was observed, never from the version.
- Put the judgement in a function that takes plain values and test it without
  Docker, including the observations it must refuse.
- Remove everything the test creates, also after a failure.

An experiment that records behavior without a known defect asserts the
behavior, calls no `Report` and uses the `observe` role.

### `versions.json`

```json
{
  "timeout": "20m",
  "runs": [
    {"role": "before", "image": "quay.io/ceph/ceph:v19.2.2", "want": {"rgw_example": "NOT_REPRODUCED"}},
    {"role": "affected", "image": "quay.io/ceph/ceph:v20.2.4", "want": {"rgw_example": "REPRODUCED"}}
  ],
  "unavailable": {"fixed": "No release contains a correction."}
}
```

- `before` is a version from before the defect was introduced, `affected` has
  it and `fixed` contains the correction. Each needs a run or a reason in
  `unavailable`.
- Prefer the versions next to the boundary: the last one before the defect,
  the first one with it and the first one with the correction. List several
  release series when the defect spans them.
- Use the official `quay.io/ceph/ceph:v<version>` images, so that the
  comparison changes nothing but the Ceph version.
- List a version only after it gave the required result in a native run.
- `want` names every defect that the version must decide. A result that `want`
  omits is printed and not judged.

### The manual

`README.md` explains the defect and its mechanism, the versions it affects,
the setup, trigger and controls, what each result means here, special host
requirements and what is not covered. Describe the current experiment. Do not
keep measured results, run times or history in it; they belong to the issue.

## Shared helpers

A helper that one experiment uses stays in its directory. When a second one
needs it, move it to `internal/harness`.

Helpers that come from ceph-testcontainers-go keep the name they have there, so
that its remaining experiments can be ported mechanically. Its `internal`
packages cannot be imported: use the public API or port the part that is
needed.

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

Run the changed experiment on all its versions and put the printed table in the
pull request, with the host architecture and the Docker version.
