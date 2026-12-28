# A removed RBD group snapshot reappears after a late COMPLETE update

## Defect

RBD creates an INCOMPLETE group record, snapshots each member image and
marks the record COMPLETE. On affected Tentacle and Umbrella releases,
only the first step checks for an existing record and allocates an order
entry. Removal deletes both the record and its order entry. A delayed
COMPLETE update can restore just the record, so a group can list a complete
snapshot that no longer exists on its member image (Ceph Tracker 81590).

See `group_snap_set` in `src/cls/rbd/cls_rbd.cc` at v13.2.0, v19.2.8,
v20.2.6 and v21.2.2. The unconditional COMPLETE write predates snapshot
ordering. The older format cannot satisfy the order checks. See
[experiment.json](experiment.json) for the comparison and release limits.

## Procedure

Use Go 1.26 or later and a Linux Docker engine. Each official image must
provide the RBD CLI and Python 3 with the rados binding. From the repository
root run one experiment at a time.

```sh
go run ./cmd/experiment run rbd/group_snap_late_complete
```

### Trigger and controls

A disposable single-OSD cluster holds two groups, each with one image and
two complete snapshots, `healthy` and `victim`. The test checks the original
IDs and states, order entries, group listings and member snapshots. In one
group, repeating COMPLETE for the existing healthy record must succeed.
Submitting INCOMPLETE for that record must return EEXIST. Neither call may
change the header or listing.

After normal removal of both victims, only the healthy snapshot may remain
in each listing and on each image. Each header must have lost exactly the
victim record and order entry. The test submits the saved COMPLETE record
to one group only. The other group's header and listing must stay unchanged,
and both images must still have only the healthy snapshot.

## Result

- **REPRODUCED** requires a successful update that restores exactly the
  saved record without its order entry. The group listing must show both
  original complete snapshots or exit with EINVAL (22) for the unordered
  record. See `src/librbd/group/ListSnapshotsRequest.cc` at v21.2.2.
- **NOT_REPRODUCED** requires an unchanged header and a successful listing
  of only the healthy snapshot. The server may reject the update with
  EINVAL or accept it without changing the header.

Other combinations, missing evidence and failed controls fail the test.

## Not covered

This checks a specific operation order. It does not measure the likelihood
of a concurrent removal or test recovery of an inconsistent group.
