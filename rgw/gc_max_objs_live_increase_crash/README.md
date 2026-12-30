# More garbage collection shards on a running gateway

## Defect

RGW removes the data of deleted objects later, in passes of garbage collection.
`rgw_gc_max_objs` is the number of shards of its queue. If the option is raised
while the gateway runs, the next pass crashes the affected versions (Ceph Tracker
75958).

The gateway reads the option at start and makes an array with the names of the
shards. `RGWGCIOManager` in
[v19.2.6 rgw_gc.cc](https://github.com/ceph/ceph/blob/v19.2.6/src/rgw/driver/rados/rgw_gc.cc)
reads it again in every pass for the size of its own lists. At the end of the pass
it goes through these lists and takes names from behind the end of the array.
[v19.2.7](https://github.com/ceph/ceph/blob/v19.2.7/src/rgw/driver/rados/rgw_gc.cc)
uses the number from the start. It also marks the option as one that a running
gateway does not change.

Quincy and Reef have no correction. Squid is corrected in 19.2.7 and Tentacle in
20.2.3. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/gc_max_objs_live_increase_crash
```

One cluster with one OSD, one gateway and one bucket. Garbage collection takes
objects 5 seconds after their deletion and runs every 10 seconds. For each run of
the workload a client uploads an object with two parts and deletes it, and the
test waits until the data pool is empty.

1. As a control, garbage collection must empty the pool with the default of 32
   shards.
2. The client uploads and deletes another object. The trigger is `ceph config set`
   with 128 shards. The test then sets an unrelated option,
   `rgw_list_buckets_max_chunk`, and waits until the running gateway has it or
   ends. The monitors send all options together, so the gateway has got the
   trigger too. A fixed gateway does not apply it.
3. The test waits until the pool is empty, and 15 seconds more for another pass,
   or until the gateway ends. It then reads the log of the gateway.
4. As a control, the gateway is restarted with 128 shards, and garbage collection
   must empty the pool again.

## Result

- `REPRODUCED`: the gateway ended, and its log reports a segmentation fault or an
  abort in garbage collection. What the memory behind the array holds is
  undefined, so both can follow.
- `NOT_REPRODUCED`: the pool is empty, and the gateway is running.
- A gateway that ended for another reason and data that stays in the pool fail
  the run.

## Not covered

A lower value of the option, and entries that stay in shards which a restarted
gateway no longer uses.
