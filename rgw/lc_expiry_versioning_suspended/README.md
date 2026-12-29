# Lifecycle expiration in a bucket with suspended versioning

## Defect

A lifecycle rule with `Expiration` removes the current objects of a bucket after
some days. In a bucket whose versioning is suspended the affected versions never
remove an object that was stored after the suspension (Ceph Tracker 65772). It is
still listed and takes space, although each pass of lifecycle succeeds.

The expiration of current objects in
[v19.2.0 rgw_lc.cc](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_lc.cc)
sets a delete marker if the bucket ever had versioning. With suspended versioning
the marker has the same key as the object, the null version. The bucket index
takes the marker for an old change and leaves the object, without an error. The
gateway has prepared the head object for the marker by then. In 17.2.8 a GET does not
find the object after that, although its data and its index entry are unchanged.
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

1. One bucket never has versioning. Another one gets versioning, which is then
   suspended. The test stores an object in each and sets a rule that expires
   objects after one day.
2. The trigger is `radosgw-admin lc process` for both buckets, three times with
   four seconds before each.
3. The test gets both objects and lists both buckets. As the control, the object
   of the bucket without versioning must be gone.

## Result

- `REPRODUCED`: the bucket with suspended versioning still lists the object. The
  run prints the status of a GET.
- `NOT_REPRODUCED`: both objects are gone.
- An object that can be read and is not listed fails the run.

## Not covered

An object from before the suspension, which has a version ID. The defect does not
concern it.
