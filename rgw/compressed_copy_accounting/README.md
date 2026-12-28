# Logical size after copying a compressed object

Run `go run ./cmd/experiment run rgw/compressed_copy_accounting` from
the repository root on a Docker host. Each image starts a fresh cluster
and gateway. The test removes the buckets and discards the cluster with
its extra pool and placement settings.

## How the size can diverge

In Tentacle, the copy filter can decompress the source and write a
destination without compression metadata. Using the input offset as the
accounted size then charges only the compressed bytes. The raw destination
and GET still contain the entire file. Compare `RGWCopyObjDPF` in
`src/rgw/rgw_op.cc` at v20.2.2 and v20.2.3, and
`RGWRados::copy_obj_data` in `src/rgw/driver/rados/rgw_rados.cc` at
v20.2.4 and v20.2.5. The correction passes the logical source size into
the copy. It applies to new copies in Tentacle 20.2.5 and Umbrella 21.2.0.

[experiment.json](experiment.json) covers the affected Tentacle releases and
the correction. A release that preserves source compression when copying
to COLD cannot exercise this path.

## What the test compares

The test enables zlib on STANDARD, adds uncompressed COLD on another
pool and restarts RGW. It writes the same compressible payload to both
classes, then copies STANDARD to COLD. Copies within each class serve
as controls. Each source and destination has its own single-object bucket.

GET must return the original bytes in every bucket. The test checks the
compression metadata, raw index size and utilized bytes. It compares
three logical sizes for each object — bucket index `accounted_size`, S3
listing `Size` and bucket statistics `rgw.main.size`. They must agree,
and both sources and both controls must retain the logical length.

* `REPRODUCED` means all three sizes of the uncompressed copy equal the
  compressed source length.
* `NOT_REPRODUCED` means all three equal the original payload length.
* A different size, a failed control or a still-compressed destination
  fails the test.

The payload fits in the object head. The test does not cover multipart
copies, encryption, quota enforcement or repair of existing index entries.
