# Reply to a sparse read behind the written part of an RBD object on an erasure coded pool

## Defect

An RBD image consists of objects that are only as long as their last write. If the data of
the image is in an erasure coded pool, the affected versions answer a sparse read behind
this end with an incomplete reply, which a client cannot decode (Ceph Tracker 74394).

The reply to a sparse read has a list of extents and then their data, each with its length
in front. An erasure coded pool has no real sparse reads, and
`PrimaryLogPG::do_sparse_read` in
[v20.2.2 PrimaryLogPG.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/osd/PrimaryLogPG.cc)
answers with an ordinary one. If nothing is left to read, it encodes the empty list of
extents and leaves out the empty data with its length.
[v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/osd/PrimaryLogPG.cc) encodes both.

librbd can hide this. In v20.2.2 it asks for no error of the single read in
[ObjectRequest.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/librbd/io/ObjectRequest.cc),
so the failure to decode the reply is lost and the program gets zeros. The test therefore
looks at the size of the reply.

Squid is corrected in 19.2.4 and Tentacle in 20.2.3, and Umbrella has the correction from
21.2.0. Quincy and Reef have none. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rbd/ec_sparse_read_past_end
```

One cluster with three OSDs, a replicated pool and an erasure coded pool with two data
shards, one coding shard and overwrites. Each case has an image of its own with 4 KiB of
data at its start. A new librbd client reads 64 KiB of the first object. It has no cache
and uses sparse reads for every size. Its debug log has the size of the reply.

1. As controls, a read at 1 MiB must return zeros for an image on the replicated pool,
   and a read at the start must return the data for an image on the erasure coded one.
   Both replies must be complete.
2. The trigger is a read at 1 MiB of an image with its data in the erasure coded pool.

## Result

- `REPRODUCED`: the reply has 4 bytes, which are the length of the list of extents.
- `NOT_REPRODUCED`: the reply has 8 bytes, with the length of the data as well, and the
  read returns 64 KiB of zeros.
- Any other reply or content fails the run.

## Not covered

What the kernel client does with the reply, and pools with `allow_ec_optimizations`.
