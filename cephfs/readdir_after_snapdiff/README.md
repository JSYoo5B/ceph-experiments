# Listing the same snapshot after snapdiff

## Defect

A backup client can lose the changed name on its second listing of a
snapshot without seeing an error (Ceph Tracker 82534). In v20.2.4
`src/client/Client.cc`, the listing position combines a hash and a count.
The diff reply contains only the changed entry. Assigning it the first
position of its hash can overwrite its cached position, so resuming after
the unchanged name skips it. This explanation comes from source inspection.
The test observes positions and names without tracing cache updates.

The affected releases include Squid 19.2.8, Tentacle 20.2.6 and Umbrella
21.2.2. No corrected release is identified in these series.

## Procedure

Run `go run ./cmd/experiment run cephfs/readdir_after_snapdiff` on Linux
with Docker. The image must include Python libcephfs with `opensnapdiff`.
The experiment uses the unmasked API. A missing binding fails the setup.

The fixture snapshots two directories twice, writing one file in each
between snapshots. One mount lists the second snapshots, takes each diff
and lists them again. The initial hash-ordered positions must show that
the changed name comes second in a pair sharing a hash in the trigger and
that the control names have distinct hashes. Each diff must identify the
changed file. A fresh mount must list both pairs in full.

## Result

With the control intact, losing just the changed name on the warm mount
means `REPRODUCED`. Two exact listings mean `NOT_REPRODUCED`. Any other
discrepancy fails the test.
