# Status of a data log of type omap that has no entries

## Defect

The gateways keep the changes for other zones in a data log with 128 shards. A log of the
older type `omap` has one object per shard, which appears with the first entry of the
shard. In the affected versions the status of the log fails until every shard has its
object (Ceph Tracker 83065). The other zones ask for this status too.

`RGWDataChangesOmap::get_info` in
[v20.2.6 rgw_datalog.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_datalog.cc)
expects the error "no such file" for a missing object. It gets an empty reply instead, and
the attempt to decode it ends with "End of buffer".
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/driver/rados/rgw_datalog.cc)
takes both errors for an empty shard.

Tentacle has the defect from 20.2.0. Squid has older code that takes a missing object for
an empty shard, and Umbrella has the correction from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/omap_datalog_info_without_shard
```

Each case has a cluster with one OSD and no gateway. New zones get a log of type `fifo`,
and Umbrella refuses to change a log to `omap`. The test therefore creates empty shard
objects before the zone exists. The first `radosgw-admin` finds them and takes the log for
one of type `omap`, as in a zone that is older than `fifo`. The command is
`radosgw-admin datalog status`.

1. As the control, all 128 shards have an object. The status must have 128 empty shards.
2. The trigger is the same command when only the first shard has an object.

## Result

- `REPRODUCED`: the command fails with "End of buffer".
- `NOT_REPRODUCED`: the status has 128 empty shards.
- Any other error or answer fails the run. So does a log that has got more objects, because
  it is of type `fifo` then.

## Not covered

The HTTP call of another zone, which gets the status 500, and how often this zone repeats
it.
