# Overlapping completions of an upload

## Defect

`CompleteMultipartUpload` holds a lock on the upload for at most `rgw_mp_lock_max_time`.
In the affected versions nobody renews the lock. If a completion takes longer, a retry of
the client starts a second one. Both write a head object with the same parts. The second
write replaces the first head and sends its parts to the garbage collection, although the
new head uses them too (Ceph Tracker 75375). The object is still listed, but its data is
gone.

`RGWCompleteMultipart::execute` in
[v20.2.6 rgw_op.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/rgw_op.cc) takes the lock
once. [v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/rgw_op.cc) renews it while the
completion runs.

Umbrella has the correction from 21.2.0. The older series have none up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multipart_complete_overlap_gc
```

One cluster with two OSDs and one gateway. The pool of the bucket index is alone on one
OSD. The lock of a completion expires after two minutes, the least that Umbrella accepts.
Each upload has two parts of 5 MiB. The test collects all garbage before it reads an
object.

1. As controls, an upload that is completed without a pause must be readable, and also one
   that is completed once during a pause of the OSD of a little more than two minutes.
2. The trigger is a pause of the same length in which the test sends the completion of an
   upload twice, the second time after the lock of the first has expired.

## Result

- `REPRODUCED`: both requests succeed, and a download answers 404, although `HeadObject`
  finds the object.
- `NOT_REPRODUCED`: the first request succeeds, and the download has the data.
- Any other combination fails the run.

## Not covered

The default lock time of ten minutes, and versioned buckets.
