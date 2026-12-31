# DeleteObjects on a bucket with notifications

## Defect

A bucket can send an event to an HTTP endpoint for every removed object. In the
affected versions one `DeleteObjects` request on such a bucket can crash the
gateway (Ceph Tracker 63580).

The gateway removes the objects of the request side by side.
`RGWDeleteMultiObj::handle_individual_object` in
[v17.2.7 rgw_op.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_op.cc)
reports the result of an object before it sends the event. The request ends with
the last result, and its memory is freed while events still wait for the endpoint.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_op.cc) sends the
event first. 17.2.6 removes the objects one after the other.

Quincy has the defect only in 17.2.7. Reef has it from its first release and is
corrected in 18.2.5. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multidelete_notification_use_after_free
```

One cluster with one OSD and one gateway. [receive_events.py](receive_events.py) runs
in the container of the gateway and answers each event after one second. The removals
of one bucket go to two topics with this endpoint, which are not persistent.

1. As a control, the removal of one object must send two events.
2. As a control, `DeleteObjects` must remove five objects of a bucket without
   notifications.
3. The trigger is `DeleteObjects` with five objects in the bucket with
   notifications. The test waits at most 20 seconds for the ten events. It does
   this three times or until the gateway ends, because freed memory can still have
   its old content.

## Result

- `REPRODUCED`: the gateway ended with a signal during or after a request. Which
  signal it is and whether the request got its answer can differ.
- `NOT_REPRODUCED`: all requests removed their objects, all events arrived, and
  the gateway still runs.
- Missing events or objects and an end without a signal fail the run.

## Not covered

Persistent topics and other kinds of endpoints.
