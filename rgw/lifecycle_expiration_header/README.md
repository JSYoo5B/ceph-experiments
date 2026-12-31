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

Run `./experiment run rgw/lifecycle_expiration_header` from the
repository root on a Linux Docker host. The test uses a single OSD and
one gateway. It reads response metadata without waiting for lifecycle
deletion.

The table in the test combines two lifecycle rules for the prefix docs/ with
four requests. One rule has only 30 noncurrent days. The other has seven
current and 90 noncurrent days. The requests read a key under docs/ without a
version ID, with the ID of its current version and with that of its older one,
and a key outside the prefix. Each case has a bucket of its own on the same
cluster with two versions of its key.

The test reads back the configuration and sends GET and HEAD, which must agree.
Version IDs and GET bytes must identify the intended object.

## Result

Only the request without a version ID under the second rule should return
`x-amz-expiration`, with its rule ID and the UTC midnight following the
modification time plus seven days. No other request should return it. This
gives NOT_REPRODUCED. A header matching the noncurrent schedule gives
REPRODUCED. As the controls, the keys outside the prefix must have no header
on any version. A missing header where one is due, an unexplained rule or
date, or disagreement between the methods or the cases fails the run.

## Not covered

Date-based actions, tags and actual deletion are outside this case.
