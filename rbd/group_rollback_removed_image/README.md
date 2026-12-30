# Rollback of a group snapshot with a removed image

## Defect

A snapshot of an image group keeps the images that were in the group at that time. If one
of them is removed from the group and the group is rolled back, the affected versions
also roll this image back (Ceph Tracker 66300). It loses the data that was written after
the snapshot.

`Group<I>::snap_rollback` in
[v17.2.7 Group.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/librbd/api/Group.cc)
does not compare the images of the snapshot with those of the group.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/librbd/api/Group.cc) refuses the
rollback if they differ.

Quincy is corrected in 17.2.8 and Reef in 18.2.5, and Squid has the correction from its
first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/group_rollback_removed_image
```

One cluster with one OSD and a pool. A program with the Python binding of librbd makes two
groups with two images each. It writes a first pattern to all images, creates a snapshot
of each group and writes a second pattern.

1. As the control, the first group is rolled back without a change. Both images must have
   the first pattern again.
2. The trigger is the removal of an image from the second group, and a rollback of this
   group. The program reads the images before and after it.

## Result

- `REPRODUCED`: the rollback succeeds, and the removed image has the first pattern.
- `NOT_REPRODUCED`: the rollback fails with `EINVAL`, and both images have the second
  pattern.
- Any other combination fails the run.

## Not covered

An image that is added to the group after the snapshot, and an image that is in another
group by then.
