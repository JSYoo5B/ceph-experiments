# Capabilities of a key after it loses one of its subvolumes

## Defect

A key can be authorized for several CephFS subvolumes. If one of them is deauthorized, the
affected versions also remove the capability for the monitors from the key (Ceph Tracker
67708). Clients with this key can no longer mount the other subvolumes.

`deny_access` in
[v20.2.0 access.py](https://github.com/ceph/ceph/blob/v20.2.0/src/pybind/mgr/volumes/fs/operations/access.py)
writes the remaining capabilities of the key without one for the monitors.
[v20.2.1](https://github.com/ceph/ceph/blob/v20.2.1/src/pybind/mgr/volumes/fs/operations/access.py)
keeps it while the key has capabilities for the MDS or the OSDs.

Quincy and Squid have no correction. Reef is corrected in 18.2.8 and Tentacle in 20.2.1,
and Umbrella has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/subvolume_deauthorize_drops_mon_cap
```

One cluster with one OSD, one MDS and one filesystem with the subvolumes `s1` and `s2`. A
program authorizes the same key for both, and the key stays in the container.

1. As the control, the program mounts `s1` with the key and writes a file.
2. The trigger is `ceph fs subvolume deauthorize` for `s2`.
3. The program reads the capabilities of the key and mounts `s1` with it again.

## Result

- `REPRODUCED`: the key has no capability for the monitors, and the mount fails.
- `NOT_REPRODUCED`: the key has the capability, and the file can be read.
- The run fails for any other combination, or if the key lost its MDS capability for `s1`
  or kept the one for `s2`.

## Not covered

Mounts that exist when the subvolume is deauthorized, and access levels other than the
default.
