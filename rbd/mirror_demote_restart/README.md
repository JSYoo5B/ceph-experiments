# Restarting an RBD mirror receiver during demotion

## Defect

A planned failover needs the receiver to finish copying the demotion
snapshot. In Squid 19.2.3 and Tentacle 20.2.0, the receiver treats an
incomplete non-primary demotion snapshot as orphaned on restart. Squid
19.2.4 and Tentacle 20.2.1 check completion before assigning that state
(Ceph Tracker 73528). See `src/librbd/mirror/GetInfoRequest.cc` at those
tags. The original branch already exists in v15.2.0, the first stable
release with snapshot mirroring, so there is no earlier comparison.

## Procedure

From the repository root, run the [version matrix](experiment.json) with

```sh
./experiment run rbd/mirror_demote_restart
```

Use a Linux Docker engine with bridge networks, kernel netem, prio and
u32 support, and a Docker CLI targeting that engine. Allow NET_ADMIN for
the helper selected by `fault.NetemHelperImage`. Each run creates two
disposable single-OSD clusters, clients and a snapshot receiver from the
selected Ceph image.

1. The receiver copies two 16 MiB images to the destination, which must have
   their exact content. Then every object of both images is written again on the
   source, without a mirror snapshot.
2. The OSD of the source sends to the receiver with only 2 Mbit/s. The limit is
   in the network namespace of the OSD.
3. The source demotes both images and must still have the new content. The
   destination must have an incomplete copy of each demotion snapshot before and
   after SIGKILL ends the receiver.
4. While the receiver is down, one image is removed from the source with force.
   Then the link gets its full speed back and the same receiver starts again.

## Result

The receiver has five minutes to complete the same copy of the one image and to
remove its replica of the other one. If it has done neither, the result is
`REPRODUCED`. If it has done both, the result is `NOT_REPRODUCED`. Only one of
them, a snapshot with another identity, a failed read or a stopped receiver
fails the test.

## Not covered

The content of the completed copy. An interrupted copy can keep a stale object
because of another defect, which the
[checkpoint experiment](../mirror_resume_checkpoint/) reproduces. The promotion of the
destination and the replication back after a complete copy are not tested either.
