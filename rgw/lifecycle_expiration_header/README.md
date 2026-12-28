# Lifecycle expiration headers on versioned objects

## Defect

On Squid 19.2.5 and Tentacle 20.2.4 the resolved object key carries an
instance even when the request omitted versionId. RGW selects the
noncurrent expiration action by that instance. Tentacle 20.2.5 and
Umbrella 21.2.0 distinguish the original request and suppress the header
for explicit versions. See `src/rgw/rgw_rest_s3.cc` and
`src/rgw/rgw_lc.cc` at those tags. The Nautilus change from v14.2.9 to
v14.2.10 adds both the header and the instance test, leaving no earlier
header control in that series.

## Procedure

Run `go run ./cmd/experiment run rgw/lifecycle_expiration_header` from the
repository root on a Linux Docker host. TestRGWLifecycleExpirationHeader
uses a single OSD and one gateway. It reads response metadata without
waiting for lifecycle deletion.

Each bucket has two versions under docs/ and a key outside that prefix.
One rule has only 30 noncurrent days. The other has seven current and
90 noncurrent days. The test reads back both configurations and compares
GET and HEAD on the plain key and explicit latest and older versions.
Version IDs and GET bytes must identify the intended object.

## Result

Only the plain request under the second rule should return
`x-amz-expiration`, with its rule ID and the UTC midnight following the
modification time plus seven days. That matrix gives NOT_REPRODUCED.
A header matching the noncurrent schedule on any in-prefix request gives
REPRODUCED. Missing eligible metadata, an unexplained rule or date,
an outside-prefix header or disagreement between methods invalidates the
run.

## Not covered

Date-based actions, tags and actual deletion are outside this case.
