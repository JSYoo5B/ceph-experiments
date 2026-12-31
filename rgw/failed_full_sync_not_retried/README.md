# Bucket that fails during the full data sync of a zone

## Defect

A zone that starts its data sync from the beginning first copies all buckets (full sync) and
then follows the data log of the other zone (incremental sync). A bucket that fails in the
full sync belongs on a list for another try. The affected versions do not put it there
(Ceph Tracker 81830). Its objects are missing until a later change in the bucket or a sync by
hand, although the sync status shows that the zone has caught up.

An entry of this list needs the time of the marker of its data log shard.
`RGWDataSyncShardControlCR` in
[v20.2.6 rgw_data_sync.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_data_sync.cc)
gets the sync status with these markers and does not store it, so the time is 0 and the entry
is dropped.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/driver/rados/rgw_data_sync.cc)
stores it.

18.2.8 and 19.2.8 have a second defect with the same result (Ceph Tracker 83102).
`RGWDataFullSyncSingleEntryCR` in
[v19.2.8 rgw_data_sync.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/driver/rados/rgw_data_sync.cc)
does not store the sync status either. Another try needs both corrections there, so
`REPRODUCED` in these versions does not show Ceph Tracker 81830 by itself. 20.2.6 and 21.2.2
have only the first defect, and 19.2.9 has both corrections.

Quincy does not have the defect. Reef, Squid, Tentacle and Umbrella have it. Squid has the
correction from 19.2.9, and the others have no release with it.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/failed_full_sync_not_retried
```

Each case has two zones, each on a cluster of its own. The gateway of the second zone stops,
and the first zone gets 30 objects in a bucket with one index shard. The second zone then
starts its data sync from the beginning.

1. As the control, nothing fails. The second zone must get all objects.
2. The trigger is the option `rgw_sync_data_inject_err_probability` of the second zone, with
   which the sync of each object fails. The test requires that no object arrives and that the
   zone records errors. It removes the option as soon as the full sync has ended.

## Result

- `REPRODUCED`: the second zone has no object after three minutes. A sync of the bucket by
  hand then copies all of them.
- `NOT_REPRODUCED`: the second zone gets all objects within three minutes.

## Not covered

Failures from a lost connection or a restart of a gateway, and buckets with several index
shards.
