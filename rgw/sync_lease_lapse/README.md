# RGW data sync after a lease expires during a read

## Defect

A destination should replicate objects once its source starts answering
again. A data sync shard can instead skip a batch and keep polling from
the end of that batch. Its persistent marker stays behind, so restarting
the destination gateway can recover the missing objects.

### Release boundary

In [Reef v18.2.8](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/driver/rados/rgw_data_sync.cc#L2034-L2045),
`RGWDataIncSyncShardCR` drains pending work, flushes the marker and
returns `-ECANCELED` if the lease expires inside the entry loop.
[Squid v19.2.0](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/driver/rados/rgw_data_sync.cc#L2089-L2155)
breaks out of the entry loop and advances the in-memory marker before
leaving the pass. If renewal succeeds before the next pass, the shard
can continue past work it never started. The same path remains in
[Squid v19.2.8](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/driver/rados/rgw_data_sync.cc#L2088-L2154),
[Tentacle v20.2.6](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_data_sync.cc#L2129-L2195)
and [Umbrella v21.2.2](https://github.com/ceph/ceph/blob/v21.2.2/src/rgw/driver/rados/rgw_data_sync.cc#L2130-L2196).

## Procedure

Run `./experiment run rgw/sync_lease_lapse` on Linux with
a local Docker engine that supports pause and unpause. The Docker CLI
and testcontainers must use the same engine. The test pauses only the
gateways it creates. It leaves connections open and changes no network
rules.

Two single-OSD clusters share a realm on a bridge network. The zone `source`
is the metadata master, and `destination` syncs from it. Both gateways use
the fixture's 30-second sync lease. The test waits for bucket metadata and
seed objects in six buckets, enables sync logging on the destination and
disables data notifications on the source. A notification could
independently schedule a bucket shard and mask a missed data log entry.

### Rounds

Before each round, all 128 shards must poll again and the previous data log
window must expire. The test pauses the destination's gateway, writes a new
object to each bucket on the source and compares the source's data log
markers before and after the writes. It checks the changed shards against
the destination's stored markers and fetches the objects from the
destination to compare their bytes. Gateway processes must stay the same
through the observation.

1. **Idle control.** Keep the destination paused for 36 seconds with the
   source available. The changed shards must lose their leases before
   reading and catch up within two minutes.
2. **Short control.** Pause the source and resume the destination. Once at
   least 100 shards have reads in flight, wait eight seconds and resume the
   source. At least one changed shard must wait through the interval. None
   may lose its lease. Require catch-up within two minutes.
3. **Lease lapse.** Repeat the second round with a 36-second wait.
   At the coroutine manager's I/O window, outstanding reads can delay
   lease renewal. Require evidence of a lost lease inside a batch. A
   logged lease loss followed by pass completion identifies that path.
   The earlier implementation instead cancels a pending read's pass
   without that message. Require a read spanning the stall, incremental
   sync cancellation and processing of the pending entry on retry.

## Result

- **NOT_REPRODUCED** requires all bytes and changed markers to match within
  three minutes of the source resuming, without a gateway restart.
- **REPRODUCED** requires missing objects (`NoSuchKey`) and persistent lag
  after three minutes. Every lagging shard must have lost its lease inside a
  batch and read from the newest source marker without starting that entry.
  Check the sync error list, restart only the destination's gateway, and
  require the bytes and markers to converge within five minutes.
- A failed condition, control, observation or recovery fails the test.
  A changed log format can prevent a decision even if replication works.

Cleanup resumes any gateway still owed a resume before terminating the
realm and both clusters. The test covers incremental data sync with one
gateway per zone. It does not cover metadata or full sync, packet loss,
host networking or multiple gateways per zone.
