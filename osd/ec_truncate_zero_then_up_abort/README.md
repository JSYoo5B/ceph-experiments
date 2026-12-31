# Truncate to zero and then up in one operation on an erasure coded pool

## Defect

One write operation can truncate an object more than once. If it truncates an
existing object to 0 and then to a larger size, the object must have that size
and consist of zeros. On an erasure coded pool the affected versions abort the
primary OSD instead (Ceph Tracker 65509).

`PGTransaction::truncate` in `src/osd/PGTransaction.h` keeps the smallest and the
last size of the operation. The transaction for the shards in
[v17.2.7 ECTransaction.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/osd/ECTransaction.cc)
handles a smallest size of 0 separately and asserts that both sizes are equal,
although the next lines handle different ones.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/osd/ECTransaction.cc) has
no such assertion.

The client sends the operation again, so the next primary aborts too, and the
placement group stops serving I/O.

Quincy is corrected in 17.2.8, and Tentacle has the correction from 20.2.0. Reef
and Squid have none. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run osd/ec_truncate_zero_then_up_abort
```

Each case has a cluster of its own with three OSDs, a replicated pool and an erasure
coded pool with two data shards, one coding shard and overwrites. An object of 8 KiB
is truncated to 0 and then to 4 KiB. The client waits at most 45 seconds for the
answer to an operation.

1. As controls, both truncates must work on the erasure coded pool in two
   operations and on the replicated pool in one.
2. The trigger is one operation with both truncates on the erasure coded pool.
3. The test then reads the state and the log of each OSD container, and the object
   if there was an answer.

## Result

- `REPRODUCED`: at least one OSD ended, its log has the failed assertion about
  the two sizes followed by the abort, and the operation got no answer.
- `NOT_REPRODUCED`: the object has 4 KiB of zeros, and all three OSDs are running.
- An OSD that ended for another reason, an answer despite an abort and an object
  with another size or other bytes fail the run.

## Not covered

Erasure coded pools with `allow_ec_optimizations`, which Tentacle added. The test
does not restart the aborted OSDs.
