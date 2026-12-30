# The list of more than 64 group snapshots

## Defect

`rbd group snap ls` lists the snapshots of a group. If there are more than 64, the
affected versions return the first 64 again and again (Ceph Tracker 57066).

The OSD reads the list in chunks of 64. `snap_list` in
[v17.2.5 cls_rbd.cc](https://github.com/ceph/ceph/blob/v17.2.5/src/cls/rbd/cls_rbd.cc)
starts every chunk at the same place until it has 1024 entries.
[v17.2.6](https://github.com/ceph/ceph/blob/v17.2.6/src/cls/rbd/cls_rbd.cc) continues
behind the last one.

Quincy is corrected in 17.2.6, and Reef has the correction from its first release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/group_snap_list_over_64
```

One cluster with one OSD and a pool. A group has one image of 4 MiB.

1. As the control, the test creates 64 snapshots of the group. The list must have each
   of them once.
2. The trigger is one more snapshot and another list.

## Result

- `REPRODUCED`: the list has snapshots more than once.
- `NOT_REPRODUCED`: it has each of the 65 snapshots once.
- A list without duplicates that lacks a snapshot fails the run.

## Not covered

Client and OSDs of different versions. The correction is in the OSD.
