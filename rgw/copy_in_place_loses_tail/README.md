# A copy of a large object onto itself

## Defect

A client can change the metadata of an object with a copy of the object onto itself. The
data stays where it is. The affected versions give the data to the garbage collection
nevertheless (Ceph Tracker 70746). After its next pass the object is still listed, but
only the start of it can be read.

`RGWRados::copy_obj` in
[v19.2.1 rgw_rados.cc](https://github.com/ceph/ceph/blob/v19.2.1/src/rgw/driver/rados/rgw_rados.cc)
sets the flag that protects the data on the state of the source, while the write uses
another state of the same object.
[v19.2.2](https://github.com/ceph/ceph/blob/v19.2.2/src/rgw/driver/rados/rgw_rados.cc)
hands the flag to the write.

Reef does not have the defect. Squid is corrected in 19.2.2, and Tentacle has the
correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/copy_in_place_loses_tail
```

One cluster with one OSD and one gateway. The test stores two objects of 10 MiB, which
have most of their data in RADOS objects of their own.

1. As the control, one object is copied to another key, and the garbage collection runs.
   The source and the copy must have the data.
2. The trigger is a copy of the other object onto itself with a new content type, and
   another pass of the garbage collection.

## Result

- `REPRODUCED`: a `HEAD` request still finds the object, but a read of it fails, or its
  answer ends or stops before all data has arrived.
- `NOT_REPRODUCED`: a read of the object returns the data.
- An object that is not found, or has other data of the full length, fails the run.

## Not covered

Objects of a multipart upload, buckets with versioning, and a copy with another storage
class.
