# Lifecycle expiration in a bucket with suspended versioning

## Defect

A lifecycle rule with `Expiration` removes the current objects of a bucket after
some days. In a bucket whose versioning is suspended the affected versions never
remove an object that was stored after the suspension (Ceph Tracker 65772). It is
still listed and takes space, although `radosgw-admin lc process` succeeds.

The expiration of current objects in
[v19.2.0 rgw_lc.cc](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_lc.cc)
sets a delete marker if the bucket ever had versioning. With suspended versioning
the marker has the same key as the object, the null version. The bucket index
takes the marker for an old change and leaves the object, without an error. The
gateway has marked the head object as pending for the marker by then. While this mark
is there, a GET does not find the object, although its data and its index entry are
still there. From the source, the gateway drops a mark that is older than
`rgw_olh_pending_timeout_sec`, one hour by default, so that a GET could find the
object again. This was not run.
[v19.2.1](https://github.com/ceph/ceph/blob/v19.2.1/src/rgw/rgw_lc.cc) sets a
marker only while versioning is enabled, and otherwise removes the object.

Quincy and Reef have no correction. Squid is corrected in 19.2.1, and Tentacle has
the correction from 20.2.0. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rgw/lc_expiry_versioning_suspended
```

One cluster with one OSD and one gateway. `rgw_lc_debug_interval` shortens a day
of a lifecycle rule to two seconds, and lifecycle runs only when the test starts
it.

The cases share the cluster, because each has a bucket of its own and lifecycle only
processes that one.

1. As the control, the bucket of one case never has versioning. The other bucket gets
   versioning, which is then suspended. The test stores an object and sets a rule that
   expires objects after one day.
2. The trigger is `radosgw-admin lc process` for the bucket, three times with four
   seconds before each. Three passes make sure that an object that stays was not just
   missed by a single one. In 17.2.8 each pass takes the same way. From the source, the
   later passes of 18.2.8 and 19.2.0 fail for this object before they reach the index,
   because of the mark of the first one. The command does not report this.
3. The test gets the object, lists the bucket and looks for the head object in the data
   pool. In the control the object must be gone.

## Result

- `REPRODUCED`: the bucket with suspended versioning still lists the object, and its
  head object is still in the data pool. The run prints the status of a GET, which was
  404 on all three affected versions.
- `NOT_REPRODUCED`: the object is gone, also from the data pool.
- An object that is listed without its data, or that is not listed but can be read or
  still has its head object in the data pool, fails the run.

## Not covered

An object from before the suspension, which has a version ID. The defect does not
concern it.
