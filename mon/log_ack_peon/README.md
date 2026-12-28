# Cluster log acknowledgements through a peon

## Defect

An OSD sends cluster log entries to its current monitor. A non-leader
monitor (peon) forwards the request to the leader and keeps a route for
the reply. Once the entries commit, the leader replies with an MLogAck
naming the last sequence. The OSD's LogClient removes queued entries
through that sequence.

In Squid 19.2.2, a request with new entries returns from preprocessing
before `no_reply`. Starting in 19.2.3, preprocessing calls `no_reply`
even when the leader will commit new entries. The empty reply consumes
the peon's route. The later MLogAck reaches the peon but cannot reach
the OSD. Tentacle and Umbrella also contain this path. See Ceph Tracker
81604, `src/mon/LogMonitor.cc` at v19.2.2 and v19.2.3, and
`src/common/LogClient.cc` at v19.2.3.

## Procedure

From the repository root on a Linux Docker host with room for three
MONs, a manager, three OSDs and administrative clients, run

```sh
go run ./cmd/experiment run mon/log_ack_peon
```

The test needs readable container logs for the whole measurement.
It checks for a stable three-member quorum with OSD sessions on both
the leader and a peon. Before measurement it can restart the busiest
monitor up to four times to obtain that layout.

### Trigger and controls

After enabling MON and MonClient debug logging, the test records log
offsets and writes a unique cluster log marker. It runs
`scrub_purged_snaps` on every OSD and requires each completion in the
committed cluster log after the marker. It allows up to a minute for
acknowledgements and compares each OSD's last send, ACK and queue
removal (`logged`). The leader-connected OSDs must acknowledge and trim
through the last send.

For each peon session, the test matches the originating OSD and log
message to a forwarded transaction ID, then checks its reply sequence.

## Result

- **REPRODUCED** requires an outstanding send with an empty route,
  a matching ACK and a discarded-request trace in that order on the
  same transaction. The queue has not trimmed through that send.
- **NOT_REPRODUCED** requires every peon to route its ACK successfully
  and every OSD to trim through the last send.

A changed election epoch, leader or session, a MonClient reconnect,
a missing control or conflicting evidence fails the test.

## Not covered

This window does not measure long-term memory growth or recovery after a
reconnect.
