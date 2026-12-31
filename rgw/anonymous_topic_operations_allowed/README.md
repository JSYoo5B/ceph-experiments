# Anonymous creation of an RGW notification topic

## Defect

The SNS compatible API of the gateway manages the topics of bucket notifications.
Only users may call it. The affected versions also accept requests without a
signature, so any HTTP client can create a topic with an endpoint of its choice
(Ceph Tracker 58167).

The operations in
[v17.2.8 rgw_rest_pubsub_common.h](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_rest_pubsub_common.h)
allow every caller, and nothing before them refuses an anonymous one. In
[v18.2.0 rgw_rest_pubsub.cc](https://github.com/ceph/ceph/blob/v18.2.0/src/rgw/rgw_rest_pubsub.cc)
the authorization of the topic API refuses anonymous callers.

Quincy has no correction. Reef, Squid and Tentacle have it from their first
releases. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/anonymous_topic_operations_allowed
```

One cluster with one OSD, one gateway and one user. Both cases run on it, each with a topic
of its own that has an HTTP push endpoint.

1. As the control, a signed `CreateTopic` must succeed, and the user must see the topic in
   `ListTopics`.
2. The trigger is an unsigned `CreateTopic`. The user then lists the topics too.

## Result

- `REPRODUCED`: the unsigned request answered 200 with the ARN of the topic, and
  the topic is listed.
- `NOT_REPRODUCED`: the unsigned request was refused with a client error, and the
  topic is not listed.
- An answer that contradicts the list and a server error fail the run.

## Not covered

The other operations on topics, such as the deletion of a topic of a user.
