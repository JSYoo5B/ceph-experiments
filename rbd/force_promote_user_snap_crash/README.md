# Forced promotion after a user snapshot

## Defect

If the primary cluster of a mirrored image is lost, an administrator promotes the copy
with `--force`. If a mirror snapshot is only partly copied, librbd rolls back to the last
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
   incomplete, and one of them the snapshot of the user before it.
3. The test stops the daemon.
4. As the control, `rbd mirror image promote --force` must work for the image without a
   snapshot of the user. It must then be primary and have the data of its last complete
   mirror snapshot, which was different before.
5. The trigger is the same command for the other image.

## Result

- `REPRODUCED`: a signal ends `rbd`, and the image is not primary.
- `NOT_REPRODUCED`: the image is primary and has the data of this mirror snapshot.
- Any other result fails the run.

## Not covered

An image without a complete mirror snapshot, and mirroring with a journal. The complete
mirror snapshot of the copy reads as zeros here, while the image itself has the first
data. This is the same on 17.2.8 and 20.2.4, and the experiment does not look for the
reason.
