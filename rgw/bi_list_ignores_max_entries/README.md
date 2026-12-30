# Limit of bi list

## Defect

`radosgw-admin bi list` prints the entries of a bucket index. The affected versions use
`--max-entries` only as the size of each read from a shard of the index, and print all
entries of all shards (Ceph Tracker 78512).

The handling of `OPT::BI_LIST` in
[v20.2.6 radosgw-admin.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/radosgw-admin/radosgw-admin.cc)
reads until no shard has more entries.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/radosgw-admin/radosgw-admin.cc)
counts the entries that it prints and stops at the limit.

Umbrella is corrected in 21.2.0. The older series have no correction up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/bi_list_ignores_max_entries
```

One cluster with one OSD and one gateway. A bucket has 100 objects in the 11 shards that a
bucket gets by default.

1. As the control, `bi list` without a limit must print 100 entries.
2. The trigger is `bi list` with `--max-entries 10`.

## Result

- `REPRODUCED`: the command prints 100 entries.
- `NOT_REPRODUCED`: it prints 10 entries.
- Any other number fails the run.

## Not covered

A limit together with `--shard-id` or `--object`.
