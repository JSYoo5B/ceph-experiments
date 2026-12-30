# Quota thread and a bucket without an index

## Defect

A placement of RGW can have the index type `indexless`. Its buckets keep no list
of their objects, which makes uploads cheaper. In the affected versions one
upload into such a bucket aborts the gateway some time later
(Ceph Tracker 63170).

The quota thread of the gateway handles all changed buckets and checks whether
they need more index shards. `RGWRados::check_bucket_shards` in
[v18.2.2 rgw_rados.cc](https://github.com/ceph/ceph/blob/v18.2.2/src/rgw/driver/rados/rgw_rados.cc)
asks for the number of shards, which asserts that the bucket has an index.
[v18.2.4](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/driver/rados/rgw_rados.cc)
returns before that for a bucket without one.

Quincy does not have the assertion. Reef is corrected in 18.2.4, and Squid has the
correction from its first release. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rgw/indexless_bucket_quota_sync_assert
```

One cluster with one OSD and one gateway, whose quota thread runs every two
seconds. The log shows when it handles a bucket.

1. As the control, the gateway must still run after the thread handled an upload
   into a bucket with an index.
2. The test changes the index type of the default placement, starts the gateway
   again and creates a second bucket, which must have no index.
3. The trigger is an upload into this bucket.
4. The test waits until the thread reached the bucket and ten seconds more, and
   gets the object.

## Result

- `REPRODUCED`: the gateway ended, and its log has the failed assertion about the
  index type.
- `NOT_REPRODUCED`: the thread handled the bucket, and the gateway still runs and
  returns the object.
- A thread that never reached the bucket and any other end of the gateway fail
  the run.

## Not covered

A repeated abort after the gateway started again.
