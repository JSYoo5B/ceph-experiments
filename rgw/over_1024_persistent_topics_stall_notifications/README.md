# More than 1024 persistent notification topics

## Defect

RGW stores the events of a persistent topic in a queue and delivers them in the
background. In the affected versions this stops for all persistent topics as soon
as there are more than 1024 of them (Ceph Tracker 73812). The uploads still
succeed.

`read_queue_list` in
[v20.2.2 rgw_notify.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/rgw/driver/rados/rgw_notify.cc)
reads the list of queues in parts of 1024 names, but asks for the first part every
time. With more names it never ends, and no queue is processed.
[v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/rgw/driver/rados/rgw_notify.cc)
goes on after the last name.

Quincy and Reef have no correction. Squid is corrected in 19.2.9 and Tentacle in
20.2.3. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/over_1024_persistent_topics_stall_notifications
```

Each case has a cluster with one OSD, one gateway and two buckets. The uploads to one
bucket go to a persistent topic, and those to the other one to a topic that is not. The
endpoint of all topics is a small HTTP server in the client container
([log_bucket_events.py](log_bucket_events.py)).

1. The control has one persistent topic. The case with the trigger has 1025, of which the
   buckets use one.
2. The test restarts the gateway and uploads an object to each bucket. The events get four
   minutes, because a new gateway waits up to 90 seconds for the queues of the old one.
3. In the control both events must arrive.

## Result

- `REPRODUCED`: the event of the persistent topic did not arrive.
- `NOT_REPRODUCED`: both events arrived.
- A missing event of the topic that is not persistent fails the run.

## Not covered

A gateway that reaches 1025 topics without a restart, and several gateways.
