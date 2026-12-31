# Timeout of the write of a head object

## Defect

RGW stores a large upload as tail objects and then writes the head object, which
makes it visible. If this last write runs into a timeout, the affected versions
take the upload as failed and delete the tail objects. The OSD can still do the
write later. A `HEAD` request then finds the object, but its data is gone (Ceph Tracker
57519).

`AtomicObjectProcessor::complete` in
[v17.2.5 rgw_putobj_processor.cc](https://github.com/ceph/ceph/blob/v17.2.5/src/rgw/rgw_putobj_processor.cc)
returns with the error, and the destructor of `RadosWriter` deletes what the upload
has written. [v17.2.6](https://github.com/ceph/ceph/blob/v17.2.6/src/rgw/rgw_putobj_processor.cc)
forgets the list of these objects after a timeout.

Quincy is corrected in 17.2.6, and Reef has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/head_write_timeout_deletes_tails
```

Two cases, each with a cluster of its own, which has two OSDs and one gateway. `rados_osd_op_timeout` is 10 seconds, because
without this option an operation has no timeout. All objects have the storage class
`COLD`, whose pool is not the default one. RGW then writes their data as tail objects to
this pool, and the head objects without data to the default pool. One OSD has the pool
with the heads, and the other all other pools. `noout` and `nodown` are set.

1. The test uploads an object of 12 MiB and puts the two pools on different OSDs. The head
   object must be in one pool and nothing of the object in the other.
2. The trigger is a pause of the OSD with the heads. The test sends another upload, which
   must fail with status 408, a timeout. Then the OSD goes on. In the control the OSD keeps
   running, and the upload must succeed.
3. The head object of the second upload must appear in its pool. After the timeout this
   shows that the late write took effect. Then the test reads the object, which in the
   control must return the data.

## Result

- `REPRODUCED`: a `HEAD` request finds the object, but a read answers 404 with the code
  `NoSuchKey`, because the head has no data and the tail objects are gone.
- `NOT_REPRODUCED`: a read returns the data.
- Any other answer fails the run.

## Not covered

Objects whose head has a part of the data, and a head write that never takes effect. The
fixed versions then leave the tail objects behind.
