# Persistent topics of the same name in two tenants

## Defect

RGW keeps the events of a persistent topic in a queue until the endpoint takes
them. In the affected versions topics with the same name in two tenants share one
queue. The deletion of one topic removes the queue, and with it the events of the
other tenant (Ceph Tracker 63018). That tenant can then not upload to a bucket with
this notification any more: RGW first reserves room in the queue, which fails with
`EINVAL`, and refuses the upload.

`RGWPSCreateTopicOp` and `RGWPSDeleteTopicOp` in
[v18.2.8 rgw_rest_pubsub.cc](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/rgw_rest_pubsub.cc)
use the name of the topic as the name of the queue.
[v19.2.0](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_rest_pubsub.cc)
puts the tenant before it.

Quincy and Reef have no correction. Squid has it from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/persistent_topic_queue_shared_by_tenants
```

The test has two cases, each with a cluster of its own: one OSD, one gateway and an
HTTP endpoint in the client container. Two tenants have a user, a bucket and a
persistent topic each.

1. The test uploads an object in each tenant, and both events must arrive.
2. It stops the endpoint and uploads an object in the second tenant. The event must
   not have arrived. The test then deletes the topic of the first tenant.
3. It starts the endpoint, uploads another object in the second tenant and waits
   at most two minutes for both events.

As the control, the topics have different names, and the second tenant must get
both events. The trigger is the same with one name for both topics.

## Result

- `REPRODUCED`: the event that waited is lost, and the later upload is refused with
  status 400 and the code `InvalidArgument`.
- `NOT_REPRODUCED`: both events arrived.
- Any other combination fails the run.

## Not covered

Events of one tenant that reach the endpoint of the other.
