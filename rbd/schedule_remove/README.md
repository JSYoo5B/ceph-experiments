# Malformed RBD schedule removal

## Defect

In the shared trash purge and mirror snapshot schedule handler, parsing the
interval and start time inside the existing-schedule branch lets invalid
requests succeed on an empty policy (Ceph Tracker 70640). Compare
`Schedules.remove` in `src/pybind/mgr/rbd_support/schedule.py` at v19.2.2
and v19.2.3. The latter parses both arguments before looking up the schedule.
The commands in v15.2.0 already use the conditional parser. The v14.2.0
`rbd_support/module.py` has neither schedule command.

## Procedure

Run `go run ./cmd/experiment run rbd/schedule_remove` with Linux Docker.
On a clean one-OSD cluster the test enables rbd_support and runs both
`rbd trash purge schedule` and `rbd mirror snapshot schedule`. Each receives
`remove dummy` and `remove 1d dummy` first without a policy and then with
a global two-day schedule.

## Result

- REPRODUCED means all four empty-policy removals returned zero.
- NOT_REPRODUCED means all four returned EINVAL (22).
- Mixed or unexpected exits fail the test. With a schedule, every removal
  must return 22. The recursive JSON listing must remain unchanged after
  each attempt. Removing the valid schedule must restore the empty listing.

## Not covered

This exercises global argument validation only. It does not wait for a
scheduled purge or mirror a snapshot.
