# Listing of keys with an underscore

## Defect

`radosgw-admin bucket radoslist` prints the names of the RADOS objects that belong to a
bucket. RGW stores a key that begins with an underscore under an escaped name, which has
one more underscore. For the head object of such a key in a versioned bucket, the affected
versions escape the name twice (Ceph Tracker 80915). The head object is then missing from
the list and looks like an orphan.

`RGWRadosList::process_bucket` in
[v19.2.8 rgw_orphan.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/rgw_orphan.cc) makes
the key of the head from the name in the index, which is already escaped, as if it were
the name of the key. `rgw_obj_key::get_oid` then adds another underscore.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/rgw_orphan.cc) makes the key from the
entry of the index, which removes the escape first.

Squid is corrected in 19.2.9 and Umbrella in 21.2.1. Quincy, Reef and Tentacle up to
20.2.6 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/radoslist_wrong_name_for_underscore_key
```

One cluster with one OSD and one gateway. The test compares the names of the list with
those that `rados ls` finds for the bucket. Each case has a bucket with one object. The
cases use one cluster, because none changes it for the others.

1. As controls, both must be equal for a normal key in a versioned bucket, and for a key
   with an underscore in a bucket without versions.
2. The trigger is a key with an underscore in a versioned bucket.

## Result

- `REPRODUCED`: the head object is not in the list. All versions except Quincy also list
  its name with a second escape, which no object has.
- `NOT_REPRODUCED`: both are equal.
- Any other difference fails the run.

## Not covered

The tool `rgw-orphan-list`, which uses the list.
