# CephFS mirror directory redistribution when a daemon joins

## Defect

The MGR mirroring module can move directories off a failed daemon yet leave
a newly joined daemon idle. In
[v16.2.7 policy.py](https://github.com/ceph/ceph/blob/v16.2.7/src/pybind/mgr/mirroring/fs/dir_map/policy.py)
the check for a 300-second interval between moves indexes a DirectoryState
object as a dictionary. This can raise `'DirectoryState' object is not subscriptable`
while picking directories to shuffle. A correction must also arrange another
attempt if a join happens inside the throttle interval.

[v16.2.6](https://github.com/ceph/ceph/blob/v16.2.6/src/pybind/mgr/mirroring/fs/dir_map/policy.py)
predates that check. The same invalid access is present in
[Squid](https://github.com/ceph/ceph/blob/v19.2.8/src/pybind/mgr/mirroring/fs/dir_map/policy.py),
[Tentacle](https://github.com/ceph/ceph/blob/v20.2.6/src/pybind/mgr/mirroring/fs/dir_map/policy.py)
and [Umbrella](https://github.com/ceph/ceph/blob/v21.2.2/src/pybind/mgr/mirroring/fs/dir_map/policy.py).
See [experiment.json](experiment.json) for the comparison set.

## Procedure

Use a Linux Docker engine with host networking and room for two independent
clusters. Run one experiment at a time. From the repository root run

```sh
go run ./cmd/experiment run cephfs/mirror_daemon_redistribution
```

Use `run -image IMAGE cephfs/mirror_daemon_redistribution` for a candidate
build. The image must contain all cluster roles, cephfs-mirror and the
Python CephFS bindings. Both clusters, clients and mirror daemons use it.

Each network variant starts fresh clusters with distinct FSIDs, one OSD,
one filesystem and one active MDS each. Pacific lacks the standby isolation
setting used by the standard filesystem fixture. The test starts its single
MDS directly, with no standby. Pacific 16.2.6 also requires the filesystem name
for `fs snapshot mirror daemon status`. On that patch the test creates the link with one
directory and no daemons, starts both explicitly, checks their registrations
with the filesystem argument and adds the other three directories. From
[16.2.7](https://github.com/ceph/ceph/blob/v16.2.7/src/pybind/mgr/mirroring/module.py)
the command takes no filesystem argument, so the standard two-daemon
bootstrap works. The same controls apply
after setup.

### Trigger and controls

1. Require both daemons to share one peer and own directories. Compare MGR
   distribution counts with each path's dirmap and the first daemon's
   admin socket. Check source snapshot IDs against the reported checkpoints
   and read the exact bytes of all four snapshots on the destination.
2. Stop the first daemon. Require all four directories to move to the
   survivor, then create and verify fresh snapshots while the stopped
   member is still in the fixture.
3. Remove the stopped daemon and wait for the survivor alone. Add a new
   container under the old name. Verify new service and watcher IDs.
   Service registrations must report the peer. Filesystem watcher addresses
   must match the daemons' admin sockets. These are separate RADOS sessions.
4. Sample the distribution for six minutes after registration. Check both
   sets of identities before and after every read. The final read starts
   at least a minute beyond the throttle, even if a split appears earlier.
   The test never requests a manual rebalance.

## Result

The runner reports `/bridge` and `/host` separately.

- **REPRODUCED** means the survivor still holds all four directories and
  the replacement holds zero. The MGR exception is diagnostic only.
- **NOT_REPRODUCED** requires both daemons to own directories at the final
  sample and a further round of snapshots to arrive with exact bytes.
- Setup, registration, failover or payload failures invalidate the run.
  Missing members, changed sessions, unreadable counts, excess totals and
  moving all four paths to the replacement also fail. A short tally is
  retried only while the observation window remains open.

This tests join-time redistribution. It does not exercise directory removal
during reassignment, a total outage or a peer disconnection. Cleanup
discards the mirror link, clients and both clusters with their policies.
