# Reading a multipart object with one part

An S3 uploader can complete a multipart upload after sending a single part.
A downloader that requests that part by number should receive exactly the
bytes it uploaded, even when the part spans multiple RGW stripes.

The manifest selects the official 19.2.0, 20.2.5 and 21.2.0 images.
The runner also accepts an image override for a compatible build. Before
starting RGW, the test checks that the client reports Ceph 19.2.0 or
later and that a numeric official image tag matches that version.

## Run

From the repository root, with Go 1.26 or later and a free Docker engine:

```sh
go run ./cmd/experiment run rgw_single_part_multipart_read
```

Each run uses one OSD, one gateway with a test TLS certificate and one
bucket in the default storage class. The client signs S3 requests with the
gateway's generated credentials. Each request has a 30-second timeout.
The runner allows 20 minutes per image, including cleanup.

## Checks

The test completes each upload through the multipart API and checks that
the first rule in the object manifest starts at part 1. A whole-object
GET must return HTTP 200, a multipart ETag ending in the expected part
count, the exact length and the original parts concatenated in order.
A whole-object HEAD must return HTTP 200 with the same ETag and length
and an empty body. Whole-object responses may omit the part count header.

1. Upload a 5 MiB part followed by a distinct 64 KiB part. Read both parts
   separately. A GET for part 3 must return HTTP 400 with S3 code
   `InvalidPart`. If this control fails, the single-part checks do not run.
2. Upload two more objects, each with one part, first 64 KiB and then 9 MiB.
   Read part 1 of each object. GET for part 2 must return HTTP 400 with
   an S3 XML error code of `InvalidPart` for both objects.

For each valid part, GET and HEAD with `partNumber` must return HTTP 200
or 206, the part's `Content-Length` and the object's
`x-amz-mp-parts-count`. GET must return the original bytes of that part.
HEAD must have an empty body.

Read errors distinguish a failure before a confirmed request write, a
failure after the write but before response headers, and a body read
failure. A partial body cannot satisfy a read. Missing status, required
headers or bytes fail the check even if the transport returned no error.

The runner uses `observe`. A pass requires every check to succeed. A failed
setup, missing response, timeout or mismatch fails the run. This check
does not reproduce the historical stall described in Ceph Tracker 66705,
identify a release boundary or classify any image as affected or fixed.
