# Forced promotion after a user snapshot

## Defect

If the primary cluster of a mirrored image is lost, an administrator promotes the copy
with `--force`. If the last mirror snapshot is incomplete, librbd rolls back to the last
complete one. The affected versions take every older snapshot for a mirror snapshot on the
way there, so that `rbd` crashes at a snapshot of the user (Ceph Tracker 70075). The image
cannot be promoted.

`get_rollback_snap_id` in
[v17.2.8 Utils.cc](https://github.com/ceph/ceph/blob/v17.2.8/src/librbd/mirror/snapshot/Utils.cc)
uses the namespace of a snapshot without a check of its type.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/librbd/mirror/snapshot/Utils.cc)
skips the other types.

Quincy has no correction. Reef is corrected in 18.2.5 and Squid in 19.2.3, and Tentacle
has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/force_promote_user_snap_crash
```

Two clusters with one OSD each, and an `rbd-mirror` daemon that copies images with
snapshots from `source` to `destination`. The data of the images is in a pool of its own.

1. Two images are copied. Their first mirror snapshot is empty, and the second one has the
   first data.
2. One of them gets a snapshot of the user, and both get new data. The data pool of the
   source then needs two replicas for any operation, but has only one, so that nobody can
   read it. Both images get a mirror snapshot. The copies must have this snapshot, but
   incomplete, and one of them the snapshot of the user before it. None of the new data
   can be copied.
3. The test stops the daemon.
4. As the control, `rbd mirror image promote --force` must work for the image without a
   snapshot of the user. It must then be primary and read the same as its last complete
   mirror snapshot did before.
5. The trigger is the same command for the other image.

## Result

- `REPRODUCED`: a signal ends `rbd`, and the image is not primary.
- `NOT_REPRODUCED`: the image is primary and reads the same as the last complete mirror
  snapshot of the copy.
- Any other result fails the run.

The second result does not mean that the image has the first data. The log tells whether
the complete mirror snapshot reads as zeros. The promoted image is then zeros too,
although the first data had been copied before. The outcome does not depend on this.

## Not covered

An image without a complete mirror snapshot, a mirror snapshot of which a part has been
copied, mirroring with a journal, and the reason why a complete mirror snapshot of the
copy can read as zeros.
