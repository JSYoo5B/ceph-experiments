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

Reef has one state for both up to 18.2.4, and got the second one together with the
correction in 18.2.5. Squid is corrected in 19.2.2, and Tentacle has the correction from its
first release.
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
   another pass of the garbage collection. The test then reads this object and the source of
   the first copy, and looks for the RADOS objects with the data of this one, which
   `radosgw-admin bucket radoslist` has listed before.

## Result

- `REPRODUCED`: these RADOS objects are gone. A `HEAD` request still finds the object, and a
  read of it has the status 200, but ends or stops after the start of the data.
- `NOT_REPRODUCED`: the RADOS objects exist, and a read of the object returns the data.
- Any other answer fails the run, and so does a source that is not complete after the
  trigger.

## Not covered

Objects of a multipart upload, buckets with versioning, and a copy with another storage
class.
