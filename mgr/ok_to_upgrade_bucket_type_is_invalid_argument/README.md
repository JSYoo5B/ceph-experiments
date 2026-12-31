# Upgrade check of a bucket with an unsupported type

## Defect

`ceph osd ok-to-upgrade` tells whether the OSDs in a CRUSH bucket can be upgraded together. It
supports the types `rack`, `chassis`, `host` and `osd`. For a bucket of another type it fails
with `EINVAL`, the code of an invalid argument (Ceph Tracker 83338). A script cannot tell this
from a mistake in the command, such as a wrong version.

`DaemonServer::_populate_crush_bucket_osds` returns the code. See
[v21.2.2 DaemonServer.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/mgr/DaemonServer.cc).

The command arrived with the defect in Tentacle 20.2.2, and Umbrella has it from 21.2.0 on. No
release has a correction. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/ok_to_upgrade_bucket_type_is_invalid_argument
```

The CRUSH map has a host with one OSD and an empty datacenter. All checks use the version of the
OSD with the suffix of a development build, because the command refuses the version of a
release.

1. As the controls, the check of the host must give a report, and the check of an unknown bucket
   must fail with `ENOENT`.
2. The trigger is the check of the datacenter.

## Result

- `REPRODUCED`: the check refuses the type of the datacenter with `EINVAL`.
- `NOT_REPRODUCED`: the check refuses the type with another code.

A check that does not refuse the type fails the run.

## Not covered

The content of the report, and the refusal of the version of a release.
