# A primary override on the merge target can stall a PG merge

When a pool shrinks from two PGs to one, the manager merges PG .1 into
PG .0. Both must be active and clean with matching acting sets, including
the primary. A primary override on .0 can keep the sets in different orders
even after the placement count drops to one.

In Squid v19.2.6 and Tentacle v20.2.4, `DaemonServer::adjust_pgs`
(`src/mgr/DaemonServer.cc`) asks `OSDMap::have_pg_upmaps`
(`src/osd/OSDMap.h`) which entries need clearing. That check sees
`pg_upmap` and `pg_upmap_items` but misses `pg_upmap_primaries`.
Monitor cleanup of pending merges cannot help when the merge never starts.
Squid v19.2.7, Tentacle v20.2.5 and Umbrella v21.2.0 include primary
overrides in the check and clear them with
`osd rm-pg-upmap-primary-all <pool>` (Ceph Tracker 76731).

There is no runnable pre-defect release. Reef v18.0.0 lacks
`osd pg-upmap-primary` in `src/mon/MonCommands.h`. Reef v18.1.0 added
the command with the incomplete merge check already in place.

## Running the experiment

On a Linux Docker engine with room for three OSDs, run this command from
the repository root with Go 1.26 or later.

```sh
go run ./cmd/experiment run mgr/pg_merge_primary_override
```

`TestPGMergeWithPrimaryOverride` uses the same image for the cluster and
client. It skips the OSD startup benchmark and creates three replicated
pools with two PGs each, size three and minimum size two. It writes 16
objects per pool and checks their bytes before the trigger, after sampling
and after restoration.

- The target pool gets an override on .0 to an acting OSD that is initially
  primary of neither PG. The test verifies that the primaries differ.
- The control pool gets its own override and keeps two PGs. Its identity,
  counts and override must survive the other pools' merges.
- The eligible pool has no override. Both it and the target are reduced
  to one PG. Sampling starts only once the eligible pool has merged.

## Reading the result

**REPRODUCED** requires at least two consecutive blocked observations
spanning two minutes. The current and pending counts stay at two while
the target and placement counts are one. The manager reports both PGs
active and clean on the same OSDs with distinct primaries and the parent
still using its override. Removing that override must let the pool merge.

**NOT_REPRODUCED** requires the target to merge without intervention,
leaving one active, clean parent and no target override. Failed controls,
unreadable observations, unexpected overrides, lost data or neither
outcome within the sampling window fail the run. The test does not cover
an override on the source or multiple merges in one pool.

The test samples at five-second intervals for up to six minutes. The
startup timeout and each PG count wait are five minutes. The operations
share a 19-minute budget measured from before startup, although the
harness starts the cluster on the test context. The 25-minute runner
timeout includes cleanup. Each override has a separate one-minute cleanup
context before client removal and the two-minute cluster termination.
Restoring the last override releases any temporary increase in
`require_min_compat_client`.
