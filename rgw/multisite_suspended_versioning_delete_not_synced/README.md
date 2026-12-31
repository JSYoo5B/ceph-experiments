# Replication of a delete in a bucket with suspended versioning

## Defect

If versioning is suspended, a delete without a version ID replaces the version `null` of
an object with a delete marker that also has the ID `null`. The affected versions do not
replicate this right (Ceph Tracker 73540). The other zone adds a marker with a new ID and
keeps the object, which can still be read by its version ID.

`RGWAsyncRemoveObj` in
[v19.2.8 rgw_cr_rados.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/driver/rados/rgw_cr_rados.cc)
removes an object as if versioning was enabled.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/driver/rados/rgw_cr_rados.cc)
also uses the state of the bucket.

Quincy and Reef have no correction. Squid is corrected in 19.2.9 and Tentacle in
20.2.2.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multisite_suspended_versioning_delete_not_synced
```

Two clusters with one OSD and one gateway each are the zones `first` and `second` of one
zonegroup. The trigger case has a bucket whose versioning is enabled and then suspended. The
control has a bucket that never had it. Both cases use the same clusters, because each has
its own bucket.

1. The test stores an object in the first zone. The second zone must return its data.
2. The trigger is a delete of the object in the first zone. The test waits until the
   second zone does not return it either, and then lists all versions in both zones.
3. As controls, the first zone must only have a marker with the ID `null` in the bucket with
   suspended versioning. The bucket without versioning must be empty in both zones.

## Result

- `REPRODUCED`: the second zone has a marker with another ID and the version `null`,
  whose data can be read.
- `NOT_REPRODUCED`: it only has a marker with the ID `null`.
- Any other listing fails the run.

## Not covered

A delete in the second zone, and buckets whose versioning is suspended after they have
several versions.
