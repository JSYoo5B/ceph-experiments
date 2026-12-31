# Upgrade check with the version of a release

## Defect

`ceph osd ok-to-upgrade` tells which OSDs of a CRUSH bucket can be upgraded to a version
without a loss of availability. It refuses the version of a release, such as `21.2.2`
(Ceph Tracker 85527). The error text says to use the value `ceph_version_short` of the OSD
metadata, but in a release this is the value that the command refuses.

The pattern for the version in
[v21.2.2 DaemonServer.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/mgr/DaemonServer.cc)
requires a suffix, which only development builds and some packages have.

The command arrived with the defect in Tentacle 20.2.2. Umbrella has it from 21.2.0, and no
release has a correction. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/ok_to_upgrade_refuses_release_version
```

One cluster with one OSD. The test reads the short version of `osd.0` from its metadata and
runs `ceph osd ok-to-upgrade osd.0` with three versions.

1. As the first control, this version with the suffix `-1-gabcdef0` must give a report.
2. As the second control, the text `tc-none` must be refused.
3. The trigger is the version without a suffix.

## Result

- `REPRODUCED`: the command refuses the format of the version with `EINVAL`.
- `NOT_REPRODUCED`: the command gives a report about the OSD.

Any other answer fails the run.

## Not covered

The content of the report, and the upgrade itself.
