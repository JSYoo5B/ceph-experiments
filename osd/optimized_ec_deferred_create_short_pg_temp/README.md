# Resumed creation of placement groups in an optimized EC pool

## Defect

An OSD that has too many placement groups withholds the creation of more. When it has
room again, it asks the monitors for a temporary acting set for these groups, only to
start their peering again. For an erasure coded pool with `allow_ec_optimizations` this
set is too short in the affected versions, and daemons that map the group abort (Ceph
Tracker 76387).

`twiddle` in
[v20.2.1 OSD.cc](https://github.com/ceph/ceph/blob/v20.2.1/src/osd/OSD.cc)
returns only the first OSD of the acting set. `OSDMap::pgtemp_undo_primaryfirst` in
[v20.2.1 OSDMap.cc](https://github.com/ceph/ceph/blob/v20.2.1/src/osd/OSDMap.cc)
reads as many OSDs from the set as the pool is wide, and the check of the vector's bounds
aborts the daemon.
[v20.2.2](https://github.com/ceph/ceph/blob/v20.2.2/src/osd/OSD.cc) fills the set up to
this width.

Tentacle is corrected in 20.2.2, and Umbrella has the correction from its first release.
Releases up to Squid do not have the optimizations.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run osd/optimized_ec_deferred_create_short_pg_temp
```

Each case has a cluster of its own with four OSDs. The test does the following with an EC
pool of two data shards and one coding shard:

1. A replicated pool with 64 groups fills the OSDs. Then the limit of `osd.0` is set to
   24 groups, which is less than it has.
2. The EC pool is created with 16 groups. `osd.0` must report in its log that it
   withholds some of them.
3. The replicated pool is deleted, so that `osd.0` has room again.

As the control, the pool has no optimizations. All its groups must become active, and all
daemons must run. The trigger is the same with a pool that has them.

## Result

- `REPRODUCED`: monitors or OSDs abort with a failed assertion in
  `OSDMap::pgtemp_undo_primaryfirst`. The leader of the monitors maps the new acting set with
  this function in `OSDMap::clean_temps` before it publishes the map to the OSDs, so it can
  abort first.
- `NOT_REPRODUCED`: all daemons run, and the 16 groups are active and clean.
- A daemon that ends for another reason, or groups that stay inactive, fail the run.

## Not covered

Data in the pool, other numbers of shards, and how to repair a cluster after the aborts.
