# Wrong signature of a trailer in a chunked upload

## Defect

A client can upload an object in signed chunks and send its checksum in a trailer
after the last one. The trailer has a signature too. If this is wrong, the
gateway must refuse the upload. The affected versions abort radosgw instead, so
one request of any user ends all requests on that gateway (Ceph Tracker 72253).

`AWSv4ComplMulti::complete` in
[v18.2.8 rgw_auth_s3.cc](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/rgw_auth_s3.cc)
throws an exception for a wrong signature, and its caller
`RGWOp::do_aws4_auth_completion` in
[v18.2.8 rgw_op.cc](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/rgw_op.cc)
does not catch it. In
[v19.2.0](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_op.cc) it does and
returns the error.

Reef checks trailers from 18.2.5 and has no correction. Squid and Tentacle have
it from their first releases. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rgw/bad_trailer_signature_abort
```

One cluster with one OSD, one gateway and one bucket. The test builds and signs
the uploads itself, each with one chunk of data and a trailer with a CRC-32
checksum.

1. As a control, an upload with correct signatures must succeed, and a GET must
   return its bytes.
2. The trigger is an upload in which only the signature of the trailer is wrong.
3. The test then reads the state and the log of the gateway container and gets
   the first object again.

## Result

- `REPRODUCED`: the upload got no answer, the gateway ended, and its log reports
  an abort after `std::system_error` with the error 2027, which nobody caught.
  This is `ERR_SIGNATURE_NO_MATCH`, which the check of the trailer throws.
- `NOT_REPRODUCED`: the upload got `403 SignatureDoesNotMatch`, and the gateway
  still serves the first object.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

A missing signature of the trailer, which goes through the same check. The test
does not restart the aborted gateway.
