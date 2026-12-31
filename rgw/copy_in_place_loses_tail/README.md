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

One cluster with one OSD and one gateway. Each case has a bucket with an object of 10 MiB,
which has most of its data in RADOS objects of its own. `radosgw-admin bucket radoslist`
lists them. The bucket also has another object that nothing changes. The cases share the
cluster, because the garbage collection only removes what an object has given up.

After a first pass of the garbage collection the object must have its data. The test then
copies the object and runs another pass.

- As the control, one case copies it to another key. The source and the copy must have the
  data.
- The trigger is a copy onto itself with a new content type. The test reads the object and
  looks for the RADOS objects with its data.

## Result

- `REPRODUCED`: these RADOS objects are gone. A `HEAD` request still finds the object, and a
  read of it has the status 200, but ends or stops after the start of the data.
- `NOT_REPRODUCED`: the RADOS objects exist, and a read of the object returns the data.
- Any other answer fails the run, and so does another object that is not complete after the
  copy.

## Not covered

Objects of a multipart upload, buckets with versioning, and a copy with another storage
class.
