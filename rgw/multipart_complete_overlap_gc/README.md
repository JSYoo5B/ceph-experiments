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
once. In 21.2.0 `MPRadosSerializer::try_lock` in
[rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/driver/rados/rgw_sal_rados.cc)
renews it after every half of its time, and
[rgw_op.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/rgw_op.cc) checks it again before
the write of the head.

Umbrella has the correction from 21.2.0. The older series have none up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multipart_complete_overlap_gc
```

The test completes an upload while an OSD is paused, once and twice. Each of the two
cases starts a cluster with two OSDs and one gateway, because it pauses a daemon. The
pool of the bucket index is alone on one OSD. The lock of a completion expires after two
minutes, the least that Umbrella accepts. Each upload has two parts of 5 MiB. The test
collects all garbage before it reads an object.

1. In both cases, an upload that is completed without a pause must be readable.
2. The OSD with the index is paused for a little more than two minutes, and the test
   sends the completion of another upload at the start of the pause. As the control, one
   completion is all, and the object must be readable.
3. The trigger is a second completion of the same upload after the lock of the first has
   expired. The pause goes on until the second request has an answer, or for 15 seconds
   more.

The first completion must not end during the pause.

## Result

- `REPRODUCED`: both requests succeed, and a download answers 404, although `HeadObject`
  finds the object.
- `NOT_REPRODUCED`: during the pause the gateway refuses the second request, because the
  first is still in progress. The first request succeeds, and the download has the data.
- Any other combination fails the run. If both requests succeed and the data is there, the
  second one can have started too late.

## Not covered

The default lock time of ten minutes, and versioned buckets.
