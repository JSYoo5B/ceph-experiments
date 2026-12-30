# RGW PUT with an empty copy source header

## Defect

A PUT with an `x-amz-copy-source` header copies the object that the header
names. An empty value names none, so the gateway must refuse the request. In the
affected versions it aborts radosgw (Ceph Tracker 72669).

`RGWCopyObj::parse_copy_location` in
[v20.2.1 rgw_op.cc](https://github.com/ceph/ceph/blob/v20.2.1/src/rgw/rgw_op.cc)
reads the first character of the name to remove a leading slash, also when the
name is empty. The release builds check the index of a string view, and the
failed check ends the process.
[v20.2.2](https://github.com/ceph/ceph/blob/v20.2.2/src/rgw/rgw_op.cc) returns
before that, and the request fails with `400 InvalidArgument`.

Quincy and Reef have no correction. Squid is corrected in 19.2.5, Tentacle in
20.2.2, and Umbrella has the correction from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/empty_copy_source_header_aborts_rgw
```

One cluster with one OSD, one gateway over plain HTTP, and one bucket.

1. As controls, a PUT without the header must store an object, and a PUT that
   names this object in the header must copy it.
2. The trigger is a signed PUT with the header present and empty.
3. The test then reads the state and the log of the gateway container and gets
   the first object again.

## Result

- `REPRODUCED`: the PUT got no answer, the gateway ended, and its log has the
  failed check of a string view followed by the abort.
- `NOT_REPRODUCED`: the PUT answered `400 InvalidArgument`, and the gateway still
  serves the first object.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

`UploadPartCopy`, which reads the header elsewhere, and names that are empty only
before a `?`. The test does not restart the aborted gateway.
