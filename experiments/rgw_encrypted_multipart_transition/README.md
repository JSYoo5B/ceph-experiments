# Reading an SSE-C multipart object after lifecycle transition

RGW encrypts each part separately. A transition to another pool replaces
the multipart manifest with a flat one. Without the original part lengths
RGW reads the copy as one encrypted stream and can return incorrect bytes
near the part boundary despite a complete, successful GET (Ceph Tracker 23264).

The first Nautilus release already copies the data in
`v14.2.0 src/rgw/rgw_rados.cc` (`RGWRados::transition_obj`). The transition
in Squid 19.2.6 and Tentacle 20.2.1 lacks the step that preserves the
lengths in `user.rgw.crypt.part-lengths`. See the corrected path in
`v19.2.7` and `v20.2.2`, `src/rgw/driver/rados/rgw_rados.cc`.

Run `go run ./cmd/experiment run rgw_encrypted_multipart_transition`
from the repository root with a local Docker engine. The test uses one
OSD and a gateway with a verified loopback HTTPS endpoint. It configures
COLD on a separate pool and verifies both placements after restart.

Three objects share two parts. The first ends 3,071 bytes past 5 MiB.
Before installing the rule, the test checks the class, encryption mode,
full bytes and a 161-byte range spanning the boundary for every object.
With background lifecycle disabled and two-second debug days, a manual
lifecycle pass moves the encrypted subject and a plaintext control under
`move/` to COLD. The encrypted control under `keep/` must stay in STANDARD.
HEAD must confirm each class and encryption mode, and both controls must
still return the original bytes.

A complete full or ranged GET of the subject with different bytes means
`REPRODUCED`. Two exact reads mean `NOT_REPRODUCED`. Transport errors,
unexpected status, incorrect range metadata or length, and failed controls
invalidate the run. Object attributes are diagnostic only. The experiment
does not cover background scheduling, replication or external key services.
