# Unordered RGW listing with pending uploads

## Defect

With the extension `allow-unordered` RGW lists a bucket without sorting the keys
of its index shards, which is faster. In the affected versions such a listing can
leave out objects without an error (Ceph Tracker 59400). A tool that copies or
checks a bucket this way misses them.

The gateway reads the entries of the index in parts.
`RGWRados::cls_bucket_list_unordered` in
[v17.2.7 rgw_rados.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_rados.cc)
notes the first entry that did not fit into a part as the last one it returned,
and the next part starts after it. A listing needs a second part if the first one
has many entries that it hides, such as those of unfinished multipart uploads.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_rados.cc) notes
only entries that it returned.

Quincy is corrected in 17.2.8 and Reef in 18.2.5.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/unordered_listing_skips_entries
```

One cluster with one OSD and one gateway. Each case lists a bucket of its own with 800
small objects, so the cases share the cluster. Two of the buckets also have 1300 multipart
uploads that were started and not finished. Every listing follows the continuation tokens
to its end.

The gateway reads 1100 entries at a time and skips the one after them. The names
of the objects and uploads decide the index shard of each entry and so the order.
With 1300 uploads the skipped entry is an object. With 1200 it is an upload, and
the listing of an affected version is complete.

- As a control, an unordered listing of the bucket without uploads must have all
  objects.
- As a control, an ordered listing of a bucket with uploads must have all objects.
- The trigger is an unordered listing of a bucket with uploads.

## Result

- `REPRODUCED`: the listing misses one object. The bucket has 2100 entries, so there is
  one part of 1100 with an entry after it.
- `NOT_REPRODUCED`: the listing has every object once.
- A listing that misses more objects or has a key in excess fails the run.

## Not covered

Versioned buckets, and pages of another size than the default of 1000 keys.
