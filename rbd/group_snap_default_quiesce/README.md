# Default quiesce policy for RBD group snapshots

## Defect

In Reef 18.2.7 and Squid 19.2.2 the C entry point `rbd_group_snap_create`
passes zero flags even when `rbd_default_snapshot_quiesce_mode` is `skip`. The
image API reads the configured default. Reef 18.2.8 and Squid 19.2.3 translate
the group client's mode to flags as well (Ceph Tracker 70632). Compare
`src/librbd/librbd.cc` and `src/librbd/Utils.cc` at those tags. The v16.2.0
implementation already has the option and passes zero for groups. The v15.2.0
implementation lacks the option needed to establish the controls.

## Procedure

Run `./experiment run rbd/group_snap_default_quiesce` from the
repository root with Docker. The selected image provides the single-OSD
cluster and a client with Python 3, ctypes, librados, librbd and the Ceph CLI.
Teardown removes the client and cluster with their disposable storage.

Each case has a group with one image. One client watches the image and
acknowledges each quiesce. In the same process another client sets the mode
and reads it back, and creates a snapshot of the image or of the group through
the C API without explicit flags. The snapshot must appear in the CLI listing.

## Result

- In `required` mode each call must produce exactly one quiesce followed by
  one unquiesce. In `skip` mode the image call must produce no callbacks.
- For the group call in `skip` mode one ordered pair means `REPRODUCED`
  and no callbacks means `NOT_REPRODUCED`.
- A failed control, missing observation, unexpected sequence or failed call
  fails the test.

## Not covered

This excludes explicit flags, multiple members, watcher failures and
the `ignore-error` mode.
