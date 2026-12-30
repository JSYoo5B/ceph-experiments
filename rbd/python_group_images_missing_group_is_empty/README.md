# Images of a missing group

## Defect

librbd returns the images of an image group. If the group does not exist, the affected
versions ignore the error of the inner call and return an empty list (Ceph Tracker 78108).
A program cannot tell an empty group from a wrong name.

Two places hide the error. `Group<I>::image_list` in
[v20.2.6 Group.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/librbd/api/Group.cc) drops the result of `group_image_list`.
The C function `rbd_group_image_list`, which the Python binding calls, turns the error for
a missing group into an empty list in
[v20.2.6 librbd.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/librbd/librbd.cc).
21.2.0 corrects both: [Group.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/librbd/api/Group.cc) returns the error, and
[librbd.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/librbd/librbd.cc) passes it on.

Umbrella has the correction from 21.2.0. The older series have none up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/python_group_images_missing_group_is_empty
```

One cluster with one OSD and a pool.

1. As the control, the test lists the images of an existing group without images with the
   Python binding and with `rbd group image list`. Both must succeed, and
   neither may name an image.
2. The trigger is the same with the name of a missing group.

## Result

- `REPRODUCED`: the Python binding returns an empty list. librbd only writes to its log
  that the group is missing.
- `NOT_REPRODUCED`: the Python binding raises the exception for a missing object.
- `rbd` must exit with 0 in both cases. Its
  [v21.2.0 Group.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/tools/rbd/action/Group.cc)
  still turns the error for a missing group into a success.
- Any other combination fails the run.

## Not covered

Other errors of the same call, such as missing capabilities.
