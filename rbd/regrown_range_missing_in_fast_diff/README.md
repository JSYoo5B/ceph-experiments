# Fast diff of an image that shrank and grew again

## Defect

A fast diff lists the objects of an image that changed between two snapshots. It reads only the
object maps of the snapshots. If an image shrinks, gets a snapshot and grows again, the data of
the cut range is gone. A fast diff from an older snapshot does not list this range
(Ceph Tracker 84719). An incremental backup from it keeps the old data there, without an error.

The diff goes through the object maps from the older to the newer snapshot. At the small one it
drops the range beyond its end, and does not remember that the range had data. This is in
`DiffRequest::process_object_map` in
[v21.2.2 DiffRequest.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/librbd/object_map/DiffRequest.cc).

The defect arrived in Quincy 17.2.8 and Reef 18.2.4, and Squid, Tentacle and Umbrella have it from
their first release on. Before, the diff kept the range and marked it as a hole at the small
snapshot. No release has a correction. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/regrown_range_missing_in_fast_diff
```

One cluster with an image for each case. An image has two objects of data and the snapshot
`full`. Two copies have the same content. The image shrinks to one object and grows to two again.
The test then applies the changes since `full` to the copies with `rbd export-diff` and
`rbd import-diff`: to one from a fast diff (`--whole-object`), and to the other from a diff that
asks the OSDs.

1. As the control, the image has no snapshot while it is small.
2. The trigger is a snapshot of the small image.

In both cases the diff from the OSDs must list the second object as a hole, and its copy must
have the content of the image.

## Result

- `REPRODUCED`: with the snapshot the fast diff lists nothing, and the copy from it differs from
  the image.
- `NOT_REPRODUCED`: the fast diff lists the second object as a hole, and the copy has the content
  of the image.

Any other combination fails the run.

## Not covered

The second defect of the report, a diff during the creation of a snapshot.
