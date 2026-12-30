# Snapshots of a missing group in Python

## Defect

`Group.list_snaps` of the Python binding asks for the snapshots of an image group. It
reserves room for ten of them first. If the group does not exist, the call fails without
filling this room. The affected versions still release ten entries with the pointers in
them, which are random memory, so that the Python process dies instead of raising an
exception (Ceph Tracker 78034).

`GroupSnapIterator` in
[v20.2.4 rbd.pyx](https://github.com/ceph/ceph/blob/v20.2.4/src/pybind/rbd/rbd.pyx) keeps the number of ten after the failure.
[v20.2.5](https://github.com/ceph/ceph/blob/v20.2.5/src/pybind/rbd/rbd.pyx) sets it to zero.

Tentacle has the defect from 20.2.0 to 20.2.4, and Umbrella has the correction from
21.2.0. Squid 19.2.9 and older series keep the number too, but they call another function
of librbd. `rbd_group_snap_list` in
[v19.2.9 librbd.cc](https://github.com/ceph/ceph/blob/v19.2.9/src/librbd/librbd.cc) first
fills the room with zeros, so that a release of the ten entries does nothing. It also
turns the error for a missing group into an empty list. `rbd_group_snap_list2` in
[v20.2.4 librbd.cc](https://github.com/ceph/ceph/blob/v20.2.4/src/librbd/librbd.cc), which
the binding calls since Tentacle, does neither.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/python_group_snaps_missing_group_crashes
```

One cluster with one OSD and a pool.

1. As the control, a program lists the snapshots of an existing group without snapshots
   one hundred times.
2. The trigger is the same program with the name of a missing group. It expects the
   exception for a missing object each time and prints the number of them at its end.

## Result

- `REPRODUCED`: a signal ends the program.
- `NOT_REPRODUCED`: the program ends normally after one hundred exceptions, or after one
  hundred empty lists, as on Squid 19.2.9 and older.
- Any other combination fails the run.

## Not covered

Other errors of the same call, such as missing capabilities.
