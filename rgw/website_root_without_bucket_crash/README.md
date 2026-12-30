# RGW website endpoint without a bucket

## Defect

The gateway serves a bucket as a static website under the bucket name followed by
`rgw_dns_s3website_name`. A request to this name without a bucket has nothing to
serve and must get an error. In the affected versions it crashes radosgw, and it
needs no credentials (Ceph Tracker 56281).

`RGWHandler_REST_S3Website::retarget` in
[v17.2.1 rgw_rest_s3.cc](https://github.com/ceph/ceph/blob/v17.2.1/src/rgw/rgw_rest_s3.cc)
reads the website configuration of the bucket without a check that the request
has one. [v17.2.2](https://github.com/ceph/ceph/blob/v17.2.2/src/rgw/rgw_rest_s3.cc)
returns `NoSuchBucket` in this case.

Quincy is corrected in 17.2.2, and Reef has the check from its first release.
[experiment.json](experiment.json) lists the comparison set. It has 17.2.3 for
Quincy, because the manager of 17.2.2 aborted in libcephsqlite before the
experiment could begin.

## Procedure

```sh
./experiment run rgw/website_root_without_bucket_crash
```

One cluster with one OSD, one gateway with the website name `website.test`, and
one bucket with a website configuration and an index document that everybody may
read. The website API is enabled by default. The requests go to the address of
the gateway with the name in the `Host` header.

1. As controls, an anonymous `GET /` for `tc-site.website.test` must return the
   index document, and one for `tc-missing.website.test`, a bucket that does not
   exist, must return 404.
2. The trigger is an anonymous `GET /` for `website.test`.
3. The test then reads the state and the log of the gateway container and gets
   the website of the bucket again.

## Result

- `REPRODUCED`: the request got no answer, the gateway ended, and its log reports
  a segmentation fault.
- `NOT_REPRODUCED`: the request got a client error, and the gateway still serves
  the website.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

A gateway where `rgw_enable_apis` puts the website API before the S3 API, which
takes every request for a website request. The test does not restart the crashed
gateway.
