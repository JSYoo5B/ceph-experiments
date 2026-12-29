# Dedup estimate with many copies of an object

## Defect

`radosgw-admin dedup estimate` lets the gateways count how many objects have the same
content. The affected versions keep the number of copies in 16 bits. With 65536 copies the
number becomes zero, and the gateway aborts (Ceph Tracker 73973).

`dedup_table_t::add_entry` in
[v20.2.6 rgw_dedup_table.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/rgw_dedup_table.cc)
adds one and asserts that the result is greater than one.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/driver/rados/rgw_dedup_table.cc)
stops at the greatest number.

Tentacle has no correction. Umbrella has it from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/dedup_estimate_refcount_overflow_abort
```

One cluster with one OSD of 8 GiB and one gateway. All objects have the same four bytes.
The estimate ignores small objects unless they come from a multipart upload, so each
object is an upload with one part.

1. As the control, the test creates 1000 objects and starts an estimate. It must load all
   objects, report duplicates and end.
2. The test adds objects up to 66000.
3. The trigger is another estimate. The test waits until it ends or the gateway stops.

## Result

- `REPRODUCED`: the gateway ended with the failed assertion `val.count > 1`.
- `NOT_REPRODUCED`: the estimate loaded all objects and ended, and the gateway runs.
- Any other end fails the run.

## Not covered

A deduplication that changes objects, and several gateways that share the work.
