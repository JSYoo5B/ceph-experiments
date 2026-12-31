# radosgw-admin object put in a versioned bucket

## Defect

In a bucket with versioning every upload adds a version. `radosgw-admin object put` does
not do this in the affected versions (Ceph Tracker 74246). It writes to a version with the
ID `null`. A second upload replaces the data of this version, which is then the current
one, and the data is lost. A version that was uploaded with S3 has an ID of its own and is
kept.

`RGWDataAccess::Object::put` in
[v20.2.6 rgw_data_access.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/rgw_data_access.cc)
writes the object without a version ID.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/rgw_data_access.cc) generates
one if the bucket has versioning.

Quincy, Reef, Squid and Tentacle have no correction, and Umbrella has it from its first
release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/admin_object_put_versioned_overwrite
```

One cluster with one OSD and one gateway. A bucket has versioning. The cases share it,
because each has a key of its own. The first version of each key is uploaded with S3.

1. As the control, two more uploads with S3 must give three versions with their data.
2. The trigger is that the two uploads are done with `radosgw-admin object put`.

The test lists the versions after each of the two uploads and reads each version by its
ID. The data of the second upload must be stored before the third.

## Result

- `REPRODUCED`: the second upload is the version `null`, and the third has replaced its
  data. The key has two versions.
- `NOT_REPRODUCED`: the key has three versions with IDs of their own and the data of the
  three uploads.
- Any other combination fails the run.

## Not covered

Buckets with suspended versioning, and the option `--object-version`.
