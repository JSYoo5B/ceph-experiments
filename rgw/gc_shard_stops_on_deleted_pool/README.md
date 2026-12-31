# Garbage collection and a deleted pool

## Defect

RGW removes the data of deleted objects later. It keeps a queue in several shards
and works through each from the start. If a data pool was deleted while the queue
has an entry for it, the affected versions stop at this entry in every pass
(Ceph Tracker 68169). All later entries of the shard stay, and their space is
never freed.

`RGWGC::process` in
[v20.2.6 rgw_gc.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_gc.cc)
leaves the shard when it cannot open the pool of an entry.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/driver/rados/rgw_gc.cc)
goes on if the pool does not exist.

Quincy, Reef, Squid and Tentacle have no correction, and Umbrella has it from its
first release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/gc_shard_stops_on_deleted_pool
```

Each case starts one cluster with one OSD and one gateway. Garbage collection has one
shard, takes objects at once and runs only when the test starts it. A second storage
class has a data pool of its own.

1. The test stores and deletes an object of 12 MiB of the second class and then one in
   the default pool, so that its entry is behind the other one. Garbage collection must
   have exactly these two entries.
2. As the control, both pools exist. One pass of garbage collection must empty them.
3. The trigger is the deletion of the pool of the second class before the other object
   is stored. Garbage collection then runs two times.

A pass is `radosgw-admin gc process --include-all`. The test reads the list of garbage
collection and the objects of the default pool before and after it.

## Result

- `REPRODUCED`: both entries and the data in the default pool are still there.
- `NOT_REPRODUCED`: there are no entries, and the pool is empty.
- Any other combination fails the run.

## Not covered

A pool of a placement target of its own, whose bucket is removed too, and the
garbage collection thread of the gateway, which uses the same function.
