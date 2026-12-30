# Repeering of an optimized EC pool

## Defect

`ceph pg repeer` makes a placement group peer again. If its pool is erasure coded
and has `allow_ec_optimizations`, the command aborts the leading monitor of the
affected version (Ceph Tracker 73897). The client then sends it to the next
leader, so one command can cost the cluster its quorum.

The command gives the placement group a temporary mapping to one OSD, its primary.
In a pool with optimizations such a mapping has its own order, and
`OSDMap::pgtemp_undo_primaryfirst` in
[v20.2.0 OSDMap.cc](https://github.com/ceph/ceph/blob/v20.2.0/src/osd/OSDMap.cc)
requires an entry for every shard to undo it. The command in
[v20.2.1 OSDMonitor.cc](https://github.com/ceph/ceph/blob/v20.2.1/src/mon/OSDMonitor.cc)
fills the mapping up to the size of the pool.

The option came with the defect in Tentacle 20.2.0, so no version is from before
it. Tentacle is corrected in 20.2.1. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run mon/repeer_optimized_ec_pg_aborts_mon
```

One cluster with three monitors, three OSDs and two EC pools with two data shards,
one coding shard and one placement group. One has `allow_ec_optimizations`.

1. As the control, the placement group of the pool without optimizations is
   repeered. The command must succeed, the pool must take a write, and all
   monitors must run.
2. The trigger is the same command for the other pool. It gets 45 seconds for an
   answer.
3. The test then reads the state and the log of each monitor container.

## Result

- `REPRODUCED`: at least one monitor aborted, the report in its log names
  `pgtemp_undo_primaryfirst`, and the command got no answer.
- `NOT_REPRODUCED`: the command succeeded, all monitors run, and the pool takes a
  write.
- A monitor that ended for another reason and any other answer fail the run.

## Not covered

Umbrella. The test does not restart the aborted monitors.
