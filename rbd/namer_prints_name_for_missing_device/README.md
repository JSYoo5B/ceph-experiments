# Name of a missing RBD device

## Defect

`ceph-rbdnamer` gets the name of a kernel device such as `rbd0` and prints the pool, the
image and the snapshot behind it. udev makes a link with this name. The affected versions
do not check whether the device exists. For a missing one they print only the separators
and exit with 0 (Ceph Tracker 79659), so that udev can make a link with a senseless name.

[v20.2.6 ceph-rbdnamer](https://github.com/ceph/ceph/blob/v20.2.6/src/ceph-rbdnamer) reads the files of the device in
`/sys/devices/rbd` and ignores errors.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/ceph-rbdnamer) exits with 1 if the directory of the device is missing.

Squid is corrected in 19.2.9 and Umbrella in 21.2.1. Quincy 17.2.8, Reef 18.2.8 and
Tentacle 20.2.6 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/namer_prints_name_for_missing_device
```

One cluster with one OSD, which only provides a container with the tools of the version.

1. The runners cannot map an image. As the control, the test therefore runs a copy of the
   helper that reads another directory than `/sys/devices/rbd`. This directory has the
   files of a mapped snapshot, and the copy must print its pool, image and snapshot.
2. The trigger is the unchanged helper with `rbd999`. The test requires that this device
   does not exist.

## Result

- `REPRODUCED`: the helper prints `/@` and exits with 0.
- `NOT_REPRODUCED`: the helper prints nothing and exits with 1.
- Any other combination fails the run.

## Not covered

A device that the kernel has mapped, and the links of udev.
