# Check for a safe stop of several OSDs

## Defect

`ceph osd ok-to-stop` tells whether all placement groups stay active when some OSDs stop.
The affected managers go through the OSDs of a placement group and remember only for the
last one whether it is to be stopped. If it is not, they skip the placement group. The
command then calls a stop safe that makes data unavailable (Ceph Tracker 81468).

`DaemonServer::_check_offlines_pgs` in
[v20.2.2 DaemonServer.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/mgr/DaemonServer.cc) sets `found` again for each OSD.
[v20.2.1](https://github.com/ceph/ceph/blob/v20.2.1/src/mgr/DaemonServer.cc) and
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/mgr/DaemonServer.cc) never set it back.

Tentacle has the defect since 20.2.2, without a correction up to 20.2.6. Umbrella has it
in 21.2.0 and is corrected in 21.2.1. Squid 19.2.9 does not have it.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/ok_to_stop_checks_only_last_osd
```

Each case has a cluster of its own with four OSDs. A pool has one placement group with
three copies and `min_size` 2. The pool `.mgr` gets a copy on each OSD and `min_size` 2, so
that it never forbids a stop.

1. The stop of each single OSD of the acting set must be safe.
2. The test runs the command for two OSDs of the acting set. The trigger is the command
   for the first two. The control asks for the last two, which all versions must refuse.
3. The test stops these two OSDs. The placement group must become inactive.

## Result

- `REPRODUCED`: the command calls the stop of the first two OSDs safe.
- `NOT_REPRODUCED`: it refuses the stop with `EBUSY`.
- Any other result fails the run.

## Not covered

A placement group that is degraded before the command, and the option `--max`.
