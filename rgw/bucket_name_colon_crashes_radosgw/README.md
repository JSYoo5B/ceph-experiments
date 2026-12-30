# RGW request for a bucket name that ends in a colon

## Defect

In the path of an S3 request, `tenant:bucket` names a bucket of a tenant. A name
that ends in the colon has no bucket, so the gateway must refuse it. In the
affected versions a request for its location crashes radosgw (Ceph Tracker 58111,
and 55765 for the same parser).

`rgw_parse_url_bucket` in
[v17.2.5 rgw_bucket.cc](https://github.com/ceph/ceph/blob/v17.2.5/src/rgw/rgw_bucket.cc)
returns the empty bucket name without an error. The request then goes on without
a bucket, and the permission check of the location request reads it.
[v17.2.6](https://github.com/ceph/ceph/blob/v17.2.6/src/rgw/rgw_bucket.cc)
refuses the empty name with `InvalidBucketName`.

Quincy has the defect from 17.2.0 to 17.2.5, and Reef has the correction from
18.2.0. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/bucket_name_colon_crashes_radosgw
```

One cluster with one OSD, one gateway and one bucket. All requests are signed by
an ordinary user.

1. As controls, `GET /<bucket>?location` must answer 200, and the same request
   for a missing bucket must answer `404 NoSuchBucket`.
2. The trigger is `GET /a:?location`.
3. The test then reads the state and the log of the gateway container and
   requests the location of the bucket again.

## Result

- `REPRODUCED`: the request got no answer, the gateway ended, and its log reports
  a segmentation fault.
- `NOT_REPRODUCED`: the request answered `400 InvalidBucketName`, and the gateway
  still answers for the bucket.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

Other requests for such a name and the copy source header, which goes through the
same parser. The test does not restart the crashed gateway.
