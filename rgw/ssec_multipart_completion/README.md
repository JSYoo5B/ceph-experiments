# Completing an SSE-C upload with and without a checksum

## Defect

For a multipart upload with customer-provided encryption keys, a client
can omit the key on completion when it declared no additional checksum.
With a checksum the gateway needs the key to process the part checksums.
A supplied key must always match.

Tentacle v20.2.3 and v20.2.4 prepare decryption for every completion in
`RGWCompleteMultipart_ObjStore_S3::get_params`. In v20.2.5 and Umbrella
v21.2.0, `verify_encryption` takes the stored checksum mode and the presence
of key headers into account. See `src/rgw/rgw_rest_s3.cc`. Older gateways
that cannot enforce both controls cannot serve as a baseline.

## Procedure

Run `./experiment run rgw/ssec_multipart_completion` from the
repository root with local Docker. One OSD and a gateway serve one upload with
one part for each case over verified loopback HTTPS. The test checks initiation,
the uploaded part and ListParts for the requested checksum mode. It sends
the customer key on encrypted initiation and part upload.

| Upload | Key on completion | Required control |
| --- | --- | --- |
| Plain | None | Success and exact readback |
| SSE-C | Original | Success and encrypted readback |
| SSE-C | Different valid key | Key MD5 rejection and no object |
| SSE-C with SHA-256 | None | InvalidArgument and no object |
| SSE-C with SHA-256 | Original | Success, composite SHA-256 and encrypted readback |

The subject uses SSE-C without a checksum and omits the key on completion.

## Result

Only HTTP 400 InvalidArgument with the missing encryption algorithm message
and no object means `REPRODUCED`. A successful completion with encrypted
readback means `NOT_REPRODUCED`. Encrypted readback requires HTTP 400
without a key and exact bytes with the original key and AES256 response
header. A 200 containing an XML error, an unexpected refusal or any failed
control invalidates the comparison. The test aborts refused uploads and
removes completed objects and the bucket.

## Not covered

The test covers neither KMS nor other checksum algorithms.
