# Rate limit of a bucket and its other settings

## Defect

`radosgw-admin ratelimit set` can limit the requests to one bucket. In the
affected versions this removes the other settings of the bucket, such as its
policy, tags and lifecycle, without a message (Ceph Tracker 70115). Requests that
the policy denied are then allowed.

RGW stores each setting as an attribute of the bucket.
`RadosBucket::merge_and_store_attrs` in
[v19.2.2 rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v19.2.2/src/rgw/driver/rados/rgw_sal_rados.cc)
adds the new attribute to the others in memory, but stores only the new one.
[v19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/rgw/driver/rados/rgw_sal_rados.cc)
stores all.

Quincy has no correction. Reef is corrected in 18.2.8 and Squid in 19.2.3, and
Tentacle has the correction from 20.2.0. [experiment.json](experiment.json) lists
the comparison set.

## Procedure

```sh
./experiment run rgw/ratelimit_set_drops_bucket_attrs
```

One cluster with one OSD, one gateway and one bucket with tags, a lifecycle rule
and a policy that denies `s3:DeleteObject` to everybody.

1. As controls, all three settings must be readable, and the owner must be refused
   to delete an object.
2. The trigger is `radosgw-admin ratelimit set` with 1024 read operations for the
   bucket. `ratelimit get` must return this value.
3. The test reads the settings and tries the deletion again.

## Result

- `REPRODUCED`: the three settings are gone, and the owner deleted the object.
- `NOT_REPRODUCED`: the settings are there, and the deletion answered
  `403 AccessDenied`.
- Any other combination fails the run.

## Not covered

Other settings, such as the default encryption, and rate limits through the admin
API of the gateway.
