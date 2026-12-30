# Bucket policy and tags in an archive zone

## Defect

An archive zone keeps all versions of the objects of another zone. In the affected
version a bucket there loses its policy, its tags and its other attributes when an
object arrives and the bucket is not versioned yet (Ceph Tracker 61188). A user
that the policy denies to read an object can then read it in the archive zone.

`RGWArchiveDataSyncModule::sync_object` in
[v17.2.8 rgw_data_sync.cc](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_data_sync.cc)
turns on the versioning of the bucket before it fetches the object. It writes the
bucket without its attributes, which removes them.

Reef still has this code, but `put_check` in
[v18.2.0 rgw_bucket.cc](https://github.com/ceph/ceph/blob/v18.2.0/src/rgw/driver/rados/rgw_bucket.cc)
turns on the versioning as soon as the archive zone gets a change of a bucket that
it already has. The object then finds a versioned bucket.

Quincy has no correction, and Reef has it from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/archive_zone_object_sync_wipes_bucket_attrs
```

Two clusters with one OSD and one gateway each are the zones `first` and `archive`
of one zonegroup. The test gives `archive` the tier type `archive`.

1. The owner creates a bucket without versioning in the first zone. When the
   archive zone has it, the owner adds a tag and a policy that denies one user to
   read the objects. As a control, the archive zone must return both and must
   accept the credentials of this user, for which a list of its buckets is requested.
2. The trigger is the first object of the bucket. Its ACL is `public-read`, so only
   the policy keeps the user from reading it.
3. When the object has reached the archive zone, the test reads the policy and the
   tags in both zones and gets the object as the denied user. As a control, the
   first zone must still have both and refuse the user.

## Result

- `REPRODUCED`: the archive zone has no policy and no tags, and the user can read
  the object there.
- `NOT_REPRODUCED`: the archive zone has both and refuses the user.
- Any other combination fails the run.

## Not covered

A bucket that does not change between its arrival in the archive zone and the first
object. Reef still writes such a bucket without its attributes. A later change of
the bucket in the first zone, which can bring the attributes back.
