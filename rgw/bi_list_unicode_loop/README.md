# Bucket index listing with non-ASCII names

## Defect

`radosgw-admin bi list` prints the entries of a bucket index. If the bucket is
versioned and names begin with a letter outside ASCII, the affected versions can
print the same entries again and again without end (Ceph Tracker 74207). A
resharding reads the index in the same way, so it does not end either.

The index of a versioned bucket has special entries, which sort between the names
that begin with an ASCII letter and the others. The listing goes through these
parts page by page, and the last entry of a page is the marker for the next one.
`list_instance_entries` in
[v20.2.6 cls_rgw.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/cls/rgw/cls_rgw.cc)
compares the type of the entries before their keys. A marker in the last part is a
plain name, which this order puts before the special entries, so they are listed
again. [v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/cls/rgw/cls_rgw.cc)
compares the keys.

Quincy, Reef and Tentacle have no correction. Squid is corrected in 19.2.9, and
Umbrella has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/bi_list_unicode_loop
```

One cluster with one OSD, one gateway and two versioned buckets with one index
shard and 1500 small objects each, which are too few for the gateway to reshard a
bucket by itself. The names begin with `e` in one bucket and with `é` in the other.

1. As the control, `bi list` for the bucket with ASCII names must end with every
   entry once, and `bucket reshard` to three shards must succeed.
2. The trigger is the same for the other bucket. The test stops the listing after
   60000 entries or 120 seconds and the resharding after 120 seconds.

## Result

- `REPRODUCED`: the listing reached 60000 entries, of which not more differ than
  in the control, and the resharding did not end.
- `NOT_REPRODUCED`: the listing has as many entries as the control, each once, and
  the resharding succeeded.
- Any other combination fails the run.

## Not covered

A bucket with fewer objects than fit on one page of the listing.
