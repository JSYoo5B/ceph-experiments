# ETag on a repeated multipart completion

## Defect

An S3 client retrying CompleteMultipartUpload needs the identity of the
same object. In affected RGW builds, `check_previously_completed` matches
the stored ETag against the part list but returns success without assigning
the response ETag (Ceph Tracker 75999). The XML element can then be empty.

Compare `src/rgw/rgw_op.cc` in Squid v19.2.6 and v19.2.7 or Tentacle
v20.2.2 and v20.2.3. The later patch in each pair assigns the stored
ETag on a match. In Octopus the successful retry path first appears in
v15.2.17 with the omission already present. Earlier patches cannot supply
the required second successful completion.

## Procedure

Run `./experiment run rgw/multipart_completion_replay_etag`
from the repository root with a local Docker engine. One OSD and one
gateway serve the test over verified loopback HTTPS. The client uploads
one known part, checks its MD5 ETag and computes the multipart ETag from
the binary digest and the part count. It signs the completion once and
sends two copies with identical URL, headers and body. Both must return
HTTP 200 with one ETag element in a completion result. The first value
must match the computed ETag. GET after the retry must return the original
bytes and the same ETag.

## Result

An empty or quoted-empty replay XML ETag means `REPRODUCED`. If the first
response also has exactly one correct HTTP ETag, a missing or empty replay
header is another symptom, and the result names both. Otherwise only XML decides. Matching values
mean `NOT_REPRODUCED`. Unexpected values, malformed results or failed
controls invalidate the run.

## Not covered

This checks sequential retries without simulating a dropped connection or
concurrent completions.
