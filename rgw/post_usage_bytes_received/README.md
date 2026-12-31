# Bytes received for a browser form upload

## Defect

RGW can log a successful browser POST with zero bytes received even though
the entire object is readable (Ceph Tracker 76157). In
`src/rgw/rgw_rest.cc` at v20.2.4, PUT enables accounting around its body
read. The two reads in `RGWPostObj_ObjStore::read_with_boundary` omit that
step. The filter starts disabled in `src/rgw/rgw_client_io_filters.h`.
Tentacle 20.2.5 and Umbrella 21.2.0 enable accounting during the POST reads.

There is no known earlier unaffected version of this SigV4 scenario.
In `src/rgw/rgw_rest_s3.cc`, the v11.2.1 form policy handler requires
`AWSAccessKeyId` and `signature`. The v12.2.0 handler accepts SigV4 but
the boundary reader already omits the accounting switch. See
[experiment.json](experiment.json) for the Reef, Squid, Tentacle and Umbrella
comparison.

## Procedure

Run `./experiment run rgw/post_usage_bytes_received` from the
repository root on a Docker host. The experiment uses one disposable Ceph
cluster and gateway per image. Removing the cluster also removes its users,
buckets, objects, configuration and usage log.

[setup.yaml](setup.yaml) enables usage logging. One case uploads a 1 MiB file
with a presigned PUT, which is the control, and the other one the same file
with a signed browser form POST. The cases share the gateway, because separate
users and buckets isolate them in the log. Before the upload the test waits for
one successful bucket creation with no prior uploads. A fresh GET must recover
the file byte for byte.

The test sums hourly usage entries per category, waits for the upload
and requires one successful operation. Missing counters, decreasing
totals, a second upload or a PUT count different from the file size fail
the test.

## Result

* `REPRODUCED` means `post_obj.bytes_received` is zero.
* `NOT_REPRODUCED` means the count lies between the file size and the full
  multipart form size, inclusive. The form includes fields and boundaries.
* Any other count fails the test.

## Not covered

This checks RGW usage entries for single uploads. It does not measure
network traffic, HTTP headers, retries or multipart upload operations.
