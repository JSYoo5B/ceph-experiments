# Truncate to a whole stripe on an optimized erasure coded pool

## Defect

Tentacle added `allow_ec_optimizations` for erasure coded pools. If an object of
such a pool is truncated to a size that ends exactly at a stripe, the affected
version aborts the primary OSD (Ceph Tracker 74128).

A truncate into a stripe has to update the coding shards, so the constructor of
`WritePlanObj` in
[v20.2.0 ECTransaction.cc](https://github.com/ceph/ceph/blob/v20.2.0/src/osd/ECTransaction.cc)
plans which data to read. With a whole stripe there is nothing to read, and it
still looks up the entry of the first shard, which does not exist.
[v20.2.1](https://github.com/ceph/ceph/blob/v20.2.1/src/osd/ECTransaction.cc)
does so only if there is something to read.

The client sends the operation again, so the next primary aborts too.

Tentacle is corrected in 20.2.1, and Umbrella has the correction from 21.2.0.
Squid does not have these optimizations. [experiment.json](experiment.json) lists
the comparison set.

## Procedure

```sh
./experiment run osd/fast_ec_truncate_stripe_aligned
```

Each case has a cluster of its own with three OSDs and an erasure coded pool with two
data shards, one coding shard and overwrites. A client writes 16 KiB to an object and
truncates it. It waits at most 45 seconds for an answer.

1. As controls, a truncate to 6000 bytes must work on a pool with
   `allow_ec_optimizations`, and one to 8192 bytes, a whole stripe, on a pool without
   them.
2. The trigger is a truncate to 8192 bytes on a pool with them.
3. The test then reads the state and the log of each OSD container, and the object if
   there was an answer.

## Result

- `REPRODUCED`: at least one OSD aborted in the constructor of `WritePlanObj`, and
  the truncate got no answer.
- `NOT_REPRODUCED`: the object has the first 8192 bytes, and all three OSDs are
  running.
- An OSD that ended for another reason, an answer despite an abort and an object
  with another size or other bytes fail the run.

## Not covered

Other numbers of shards and other stripe units. The test does not restart the
aborted OSDs.
