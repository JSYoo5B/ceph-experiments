# Abort during the completion of an upload

## Defect

`CompleteMultipartUpload` holds a lock on the upload while it writes the head object. In
the affected versions `AbortMultipartUpload` does not look at this lock. It sends the
parts to the garbage collection while the completion still waits (Ceph Tracker 68982).
Both requests succeed, and the object is listed, but its data is gone.

`RGWAbortMultipart::execute` in
[v19.2.2 rgw_op.cc](https://github.com/ceph/ceph/blob/v19.2.2/src/rgw/rgw_op.cc) calls `abort`
at once. [v19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/rgw/rgw_op.cc) takes the lock of
the completion first.

Reef is corrected in 18.2.5 and Squid in 19.2.3. Quincy has no correction up to 17.2.8.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/abort_during_complete_removes_tail_data
```

Each case has a cluster with two OSDs and one gateway. The pool of the data is alone on
one OSD. Each upload has one part of 5 MiB.

1. An upload that is completed without a pause must be readable.
2. The test pauses the OSD with the data and completes another upload, which has to wait.
   In the case with the trigger, it aborts this upload three seconds later. The abort must
   end during the pause, and the completion must not.
3. The OSD goes on, and the completion must succeed. The test collects all garbage and
   reads the object.

The case without an abort is the control: the object must have its data.

## Result

- `REPRODUCED`: both requests succeed, and a download answers 404, although `HeadObject`
  finds the object.
- `NOT_REPRODUCED`: the abort is refused with 409 for the lock, and the download has
  the data.
- Any other combination fails the run.

## Not covered

Tentacle and Umbrella, and an abort at other points of the completion.
