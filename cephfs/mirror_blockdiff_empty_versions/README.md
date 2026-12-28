# CephFS mirror blockdiff across two empty object versions aborts the MDS

## Defect

`cephfs-mirror` synchronizes a snapshot incrementally when the previous one is
still on the source. For a file that changed between the two it asks the
source MDS which blocks changed (a blockdiff request). Whatever the versions
of the file's objects look like, the MDS must answer and stay up. In affected
releases it aborts when an object is empty in both snapshots
(Ceph Tracker 82726). With a single MDS the filesystem then has no metadata
server and the snapshot does not arrive.

### Mechanism

`MDCache::aggregate_snap_sets` in
[v19.2.3 MDCache.cc](https://github.com/ceph/ceph/blob/v19.2.3/src/mds/MDCache.cc)
walks from the object version of the previous snapshot to that of the current
one. When the next version is empty it treats the object as a hole and passes
the length of the version before it to `interval_set::union_insert`. When that
version is empty too, the length is zero. In
[v19.2.3 interval_set.h](https://github.com/ceph/ceph/blob/v19.2.3/src/include/interval_set.h)
`union_insert` goes through `insert`, which asserts `len > 0`.

The request, the aggregation and the defect arrived together in 19.2.3.
[v19.2.2](https://github.com/ceph/ceph/blob/v19.2.2/src/tools/cephfs_mirror/PeerReplayer.cc)
has no blockdiff request, and 19.2.8 still has both functions unchanged. The
aggregation is the same in Tentacle and Umbrella, but from their first
releases `union_insert` in
[v20.2.0 interval_set.h](https://github.com/ceph/ceph/blob/v20.2.0/src/include/interval_set.h)
ignores a zero length. See [experiment.json](experiment.json) for the comparison
set.

## Procedure

Use a Linux Docker engine with room for two clusters. From the repository root
run

```sh
go run ./cmd/experiment run cephfs/mirror_blockdiff_empty_versions
```

Each image supplies both clusters, their clients and the mirror daemon, and
needs `cephfs-mirror` and the Python CephFS bindings. Each cluster has one OSD
and one filesystem with one MDS and no standby. The mirror has one daemon and
one directory, `/probe`.

Umbrella copies files up to `cephfs_mirror_blockdiff_min_file_size`, 16 MiB by
default, whole and never asks for their blocks. The test sets it to 0 on the
source cluster where the setting exists. Squid and Tentacle always ask.

### Trigger and controls

`/probe` holds `f`, the trigger file, and `g`, which always has data. The MDS
examines only the objects that the file size spans, so `f` is extended to 4096
bytes without data: its first object exists, is empty and is examined.
`rados listsnaps` gives the size of each object version, and the MDS counter
`req_blockdiff_latency` the number of requests served.

1. Baseline `s1`: both files hold 1 MiB. The snapshot must arrive.
2. Control `s2`: `f` is truncated to nothing and extended, and the start of `g`
   is rewritten. The first object of `f` must have data in `s1` and an empty
   head, and that of `g` data in both. The snapshot must arrive through
   further blockdiff requests, served by an MDS process that stays the same.
3. Trigger `s3`, with the mirror daemon stopped: one byte is written to `f`
   and flushed, so that the object store keeps the empty object as the version
   of `s2`. Then `f` is truncated and extended again. Both versions must be
   empty, `g` unchanged and the MDS process still the same.
4. The daemon starts again. The test waits until the mirror reports `s3` as
   synchronized, the MDS container stops or four minutes pass.

A snapshot has arrived when the mirror reports it and both files have the
source's size and SHA-256 on the destination.

## Result

- `REPRODUCED`: the MDS container of the control stopped with a nonzero exit
  code and was not restarted. Its log, read to the end, has
  `FAILED ceph_assert(len > 0)` followed by a backtrace line with
  `MDCache::aggregate_snap_sets(`.
- `NOT_REPRODUCED`: the same MDS process is active, served further blockdiff
  requests, and `s3` arrived. Only `f` changed in `s3`, so the requests were
  for `f`.
- `condition not established` or `control failed`: `s1` or `s2` did not behave
  as described.
- `trigger not established`: the two empty versions did not appear, or a live
  MDS was never asked. An image that copies `f` whole ends here.
- `outcome not observed`: the MDS container, the FSMap, the log or the counter
  could not be read after the trigger.
- `another fault`: the MDS ended in another way or was replaced, or it is live
  and `s3` is missing or different.

All but the first two fail the run. An image whose backtrace has no function
names fails as `another fault`.

## Not covered

A filesystem with a standby MDS, which may abort in turn when the mirror
retries, Umbrella's default threshold with a file above it, and an empty
object that is not the file's first.
