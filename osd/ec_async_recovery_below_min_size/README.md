# Asynchronous recovery of an EC pool and min_size

## Defect

A shard that missed writes can be recovered while clients go on without it. The
placement group then leaves its OSD out of the acting set. In the affected versions
an erasure coded pool does this even if fewer shards than `min_size` remain
(Ceph Tracker 62338). The placement group then blocks all I/O until the recovery
is over, although enough OSDs are up.

`PeeringState::choose_async_recovery_ec` in
[v17.2.7 PeeringState.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/osd/PeeringState.cc)
only checks that the remaining shards can restore the data.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/osd/PeeringState.cc) also
compares their number with `min_size`.

Quincy is corrected in 17.2.8 and Reef in 18.2.5, and Squid has the correction from
its first release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run osd/ec_async_recovery_below_min_size
```

One cluster with four OSDs and a pool with two data shards, two coding shards, one
placement group and `min_size` 3. `osd_async_recovery_min_cost` is 0, so one missed
object is enough for an asynchronous recovery. Recovery is off with `norecover`,
which keeps this state.

1. As controls, writes must succeed with all four OSDs and with one of them
   stopped. Its shard misses the objects of the second control.
2. The trigger is the stop of a second OSD and the start of the first one. Three
   shards are up, of which one misses objects.
3. The test writes an object with a limit of 30 seconds and reads the state and the
   acting set of the placement group. As the control, its number of degraded copies must
   be above the number of objects, so the shard that came back still misses some.

The order in step 2 matters. A shard gets the log of the primary when it comes
back, and the next peering then takes it for complete. If it came back before the
second OSD stopped, the placement group would keep it.

## Result

- `REPRODUCED`: the write got no answer, and the placement group is `peered` with
  fewer than three acting shards.
- `NOT_REPRODUCED`: the write succeeded, and the placement group is active with
  three acting shards.
- Any other combination fails the run.

## Not covered

The end of the blocked state when recovery is allowed again, and pools with other
numbers of shards.
