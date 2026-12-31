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

Run `./experiment run cephfs/readdir_after_snapdiff` on Linux
with Docker. The image must include Python libcephfs with `opensnapdiff`.
The experiment uses the unmasked API. A missing binding fails the setup.

Each case has a directory with two files, takes two snapshots of it and writes
to one file in between. One mount lists the second snapshot, reads the snapdiff
between the two and lists the second snapshot again. The snapdiff must identify
the changed file. A new mount must list both names. The cases share the cluster,
because each has a directory and mounts of its own.

- In the control the names have different hashes, and the second listing must
  have both.
- In the other case the names share a hash, and the changed one comes second.

The test reads the hashes from the positions of the first listing, which must be
hash-ordered.

## Result

With the names that share a hash, losing just the changed name in the second
listing means `REPRODUCED`. Both names, each once, mean `NOT_REPRODUCED`. Any
other listing, a control that loses a name and a condition that does not hold
fail the test.
