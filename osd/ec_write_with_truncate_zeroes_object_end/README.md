# Write and truncate in one operation on an erasure coded pool

## Defect

A client can send a write and a truncate of an object in one operation. An erasure coded
pool changes objects in whole stripes. If the new size is within a stripe, and the write ends
before it in the same stripe, the affected versions set all bytes after the write to zero
(Ceph Tracker 82864). The data between the end of the write and the new size is lost, and the
client gets no error.

The OSD fills a write with zeros up to the end of its stripe if the write appends to the
object. `ECTransaction::generate_transactions` in
[v19.2.8 ECTransaction.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/osd/ECTransaction.cc)
sets the start of the appended part (`append_after`) to the stripe of the truncate.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/osd/ECTransaction.cc) sets it to the
end of this stripe.

All releases with overwrites on erasure coded pools have the defect up to the correction in
Squid 19.2.9. Quincy, Reef, Tentacle and Umbrella have no release with the correction. Pools with the optimizations of Tentacle
(`allow_ec_optimizations`) use other code. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run osd/ec_write_with_truncate_zeroes_object_end
```

One cluster with an erasure coded pool of two data shards and one coding shard, with stripes
of 8 KiB. An object has 16 KiB of the byte `a`. The change is a write of 4 KiB with the byte
`b` at 8 KiB and a truncate to 16000 bytes.

1. As the first control, the write and the truncate are two operations.
2. As the second control, one operation has both, on a replicated pool.
3. The trigger is one operation with both on the erasure coded pool.

## Result

- `REPRODUCED`: the 3712 bytes after the write are zeros.
- `NOT_REPRODUCED`: they still have the byte `a`.

Any other content fails the run.

## Not covered

The clients that can send such an operation, librbd and CephFS, and other sizes of stripes.
