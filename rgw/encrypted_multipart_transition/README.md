# Reading an SSE-C multipart object after lifecycle transition

## Defect

RGW encrypts each part separately. A transition to another pool replaces
the multipart manifest with a flat one. Without the original part lengths
RGW decrypts the copy as one encrypted stream (Ceph Tracker 23264). A GET
still succeeds with the right length, but the plaintext is wrong from the end
of the first part onward.

`AES_256_CBC` in `v20.2.1 src/rgw/rgw_crypt.cc` encrypts every 4 KiB chunk on
its own and derives its IV from the offset in the part. The bytes of an
incomplete last 16-byte block are encrypted differently. The first part here
ends 15 bytes into such a block. In one stream those 15 bytes are taken for a
part of a full block, and no later cipher block starts where RGW expects it.
The rest of the first part decrypts correctly. Part lengths that end on a
block or chunk boundary were not examined.

The first Nautilus release already copies the data in
`v14.2.0 src/rgw/rgw_rados.cc` (`RGWRados::transition_obj`). The transition
in Squid 19.2.6 and Tentacle 20.2.1 lacks the step that preserves the
lengths in `user.rgw.crypt.part-lengths`. See the corrected path in
`v19.2.7` and `v20.2.2`, `src/rgw/driver/rados/rgw_rados.cc`.

## Procedure

Run `./experiment run rgw/encrypted_multipart_transition` from the
repository root with a local Docker engine. The test uses one OSD and a
gateway with a verified loopback HTTPS endpoint. The gateway starts with
COLD on a separate pool, and the test verifies both placements.

The test moves three objects of the same two parts, each in a bucket of its own
on the same cluster. The first part ends 3,071 bytes past 5 MiB. Before
installing the rule, the test checks the class, encryption mode, full bytes
and a 161-byte range spanning the boundary. With background lifecycle disabled
and two-second debug days, a manual lifecycle pass then moves the objects under
`move/` to COLD. HEAD must confirm the class and encryption mode afterwards. Each
bucket also has a small plaintext object under `move/`, which must be in COLD, so
that the pass has handled the bucket.

- The trigger is an encrypted object under `move/`.
- As controls, a plaintext object under `move/` and an encrypted object under
  `keep/`, which must stay in STANDARD, must still return the original bytes.

## Result

A complete full or ranged GET of the moved encrypted object with different
bytes means `REPRODUCED`. Two exact reads mean `NOT_REPRODUCED`. Transport
errors, unexpected status, incorrect range metadata or length, and failed
controls fail the run. Object attributes are diagnostic only.

## Not covered

The experiment does not cover background scheduling, replication or external
key services.
