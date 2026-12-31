# Copy in a bucket with suspended versioning

## Defect

`CopyObject` makes an object of its own. In the affected versions a copy in a
bucket with suspended versioning stays tied to its source. When the source is
deleted, the copy cannot be read any more (Ceph Tracker 64340).

An object that was stored while versioning was enabled has attributes that lead
to its current version, the object logical head. `RGWRados::copy_obj` in
[v17.2.7 rgw_rados.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_rados.cc)
copies them with the other attributes, so the copy leads to the versions of the
source. [v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_rados.cc)
removes them if versioning is suspended in the destination.

Quincy is corrected in 17.2.8 and Reef in 18.2.4.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/suspended_copy_keeps_olh
```

Each case has a cluster of its own with one OSD, one gateway and one bucket, because an
affected gateway can abort.

1. The test uploads an object twice and copies it within the bucket. As the control, the
   bucket of one case never has versioning. In the other case versioning is enabled for
   the first upload and suspended before the second one. A GET of the copy must return
   the data in both cases.
2. The trigger is the deletion of the source.
3. The test reads the copy again. In the control it must still have its data.

## Result

- `REPRODUCED`: the copy in the bucket with suspended versioning does not exist or
  is empty, or the gateway aborted in the request for it. 17.2.7 aborts: nobody catches
  the exception `end_of_buffer` from the decoding of an attribute. The log of the gateway
  must have this exception and the signal after the start of a request that did not
  finish.
- `NOT_REPRODUCED`: the copy has its data.
- Any other answer and any other end of the gateway fail the run.

## Not covered

A copy to another bucket.
