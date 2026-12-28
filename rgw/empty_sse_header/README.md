# RGW PUT with an empty server-side encryption header

## Defect

A client builds its PUT headers from configuration and sends
`x-amz-server-side-encryption` with an empty value when no algorithm is
configured. S3 treats a present header as a request for server-side
encryption, so an empty value is an invalid algorithm and the PUT must be
refused with `400 InvalidArgument`.

### Mechanism

`rgw_s3_prepare_encrypt` in
[`src/rgw/rgw_crypt.cc`](https://github.com/ceph/ceph/blob/v20.2.4/src/rgw/rgw_crypt.cc)
of Tentacle 20.2.4 enters its `x-amz-server-side-encryption` branch only when
the value is not empty. An empty header is handled as if it were absent, and
the PUT stores an unencrypted object. Tentacle
[20.2.5](https://github.com/ceph/ceph/blob/v20.2.5/src/rgw/rgw_crypt.cc) tests
whether the header is present, so the empty value reaches the algorithm check
and is refused.

Squid [19.2.5](https://github.com/ceph/ceph/blob/v19.2.5/src/rgw/rgw_crypt.cc)
also skips an empty value. It checks for a secure transport before the
algorithm, so over plain HTTP it refuses the invalid-algorithm control with
`InvalidRequest`. The control then fails, and the experiment gives no result
for Squid.

This is a malformed-input difference. Nothing is stored unencrypted that the
request asked to encrypt with a valid algorithm.

## Procedure

```sh
go run ./cmd/experiment run rgw/empty_sse_header
```

One cluster with one OSD, one gateway over plain HTTP, and two buckets without
default encryption, one of them versioned. No KMS is needed, because no request
names a valid algorithm.

| Step | Header | Required answer |
| --- | --- | --- |
| Control `invalid` | `AES-INVALID` | 400 `InvalidArgument`, no object |
| Control `omitted` | absent | 200, an unencrypted object with the exact bytes |
| Trigger `empty-new-key` | present and empty | 400 `InvalidArgument`, no object |
| Trigger `empty-overwrite` | present and empty, on an existing versioned key | 400 `InvalidArgument`, the seed version unchanged |

Before any gateway request, the same signer and transport send the empty
header to a local listener, which must receive it empty and signed. A client
that drops empty headers could not reproduce anything. After each PUT a fresh
GET reads the stored state.

## Result

- `REPRODUCED`: an empty-header PUT answers 200, and the bytes read back
  without encryption.
- `NOT_REPRODUCED`: both PUTs answer `400 InvalidArgument`, and the stored
  state is unchanged.
- Any other status, or a stored state that contradicts the answer, fails the
  test.

## Not covered

An empty header on `CopyObject`, `CreateMultipartUpload` or `PostObject`, an
empty `x-amz-server-side-encryption-customer-algorithm`, and valid `AES256` or
`aws:kms` requests.
