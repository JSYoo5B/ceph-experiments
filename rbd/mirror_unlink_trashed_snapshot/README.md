# Unlinking a receiver from a trashed RBD mirror snapshot

## Defect

After copying the next snapshot, the receiver unlinks its peer from the
previous sync point. If removal has moved that snapshot into the trash,
the old request rejects its namespace with EINVAL. This stops image
replay and can expose `up+error` until the daemon restarts the replayer.
The correction treats a trashed snapshot like a missing one, allowing
replay to continue (Ceph Tracker 68279).

Compare `src/librbd/mirror/snapshot/UnlinkPeerRequest.cc` at v19.2.3
and v19.2.4 or v20.2.1 and v20.2.2. Tentacle 20.2.0 also has the
refusal path. Octopus v15.2.0 already rejects non-mirror namespaces.
Earlier stable series lack snapshot mirroring.

## Procedure

Run the [boundary versions](experiment.json) from the repository root.

```sh
./experiment run rbd/mirror_unlink_trashed_snapshot
```

Use Linux Docker with bridge networking and readable container logs. Two
disposable single-OSD clusters, clients and one forward receiver use the
selected Ceph image. The destination sets client `debug_rbd_mirror` to 10
and the source sets the mirror peer's `debug_rbd` to 15. The link is already
running then and gets both levels from the monitors, which must happen
before S1 is unlinked. These settings apply only to the disposable clusters.
Cleanup removes the link and both sites. No traffic shaping is needed.

### Trigger and controls

Verify initial replication, rewrite the image and identify the single
new primary mirror snapshot S1. Require its exact payload and completed
copy on the destination and its peer link on the source. A format-2
clone holds S1 while removal moves it to the trash. Verify S1 by ID,
original name and namespace before and after the next snapshot's sync.
This fixes the state at unlink time without relying on a removal race.

## Result

- REPRODUCED requires an unlink of S1, the request's refusal of that
  snapshot and replayer errno 22 before the next unlink.
- NOT_REPRODUCED requires an explicit skip of S1 as missing or trashed
  with no corresponding failure. A fully removed snapshot, conflicting
  evidence, another errno or missing log evidence fails the test.

Both outcomes require a later write to replicate exactly and a final
check of the accumulated receiver log. A transient status or a delay
alone cannot decide the outcome.

## Not covered

This experiment does not measure the frequency of the race or the duration
of an outage.
