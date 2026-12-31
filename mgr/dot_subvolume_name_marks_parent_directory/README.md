# Subvolume names that lead to a parent directory

## Defect

The manager builds the path of a CephFS subvolume from the name of its group and its own
name. The affected versions do not check the name. The name `.` and an empty name lead to
the directory of the group, and `..` leads to the directory of all groups. A command that
opens such a subvolume puts the flag for a subvolume on this directory (Ceph Tracker
79962). The MDS allows no subvolume below another one, so that no new subvolume can be
created there.

`SubvolumeV1.open` in
[v20.2.6 subvolume_v1.py](https://github.com/ceph/ceph/blob/v20.2.6/src/pybind/mgr/volumes/fs/operations/versions/subvolume_v1.py) sets the flag for every path that exists.
[v19.2.9 subvolume_base.py](https://github.com/ceph/ceph/blob/v19.2.9/src/pybind/mgr/volumes/fs/operations/versions/subvolume_base.py) refuses these names.

Only Squid has a correction, in 19.2.9. Quincy 17.2.8, Reef 18.2.8, Tentacle 20.2.6 and
Umbrella 21.2.2 have the defect.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/dot_subvolume_name_marks_parent_directory
```

Each case has a cluster of its own with one OSD and one filesystem, because the name `..`
changes the directory of all groups. One group has one subvolume. The MDS must take neither
the directory of the group nor the one of all groups for a subvolume.

1. The control is `ceph fs subvolume info` with an unknown name. It must fail with
   `ENOENT`, and both directories must still not be subvolumes after it.
2. The triggers are `ceph fs subvolume info` with the name `.`,
   `ceph fs subvolume metadata set` with an empty name, and `ceph fs subvolume info` with
   the name `..`.
3. After the command the test asks the MDS about the directory to which the name leads,
   and creates another subvolume in the group. In the control this must work.

## Result

- `REPRODUCED`: after each trigger the directory is a subvolume, and the create fails with
  `EINVAL`.
- `NOT_REPRODUCED`: each trigger fails with `EINVAL`, no directory is a subvolume, and the
  creates work.
- Any other combination fails the run, also if only some of the names have the defect.

## Not covered

Names with a slash, and other commands that open a subvolume.
