# Redirects across RGW zonegroups

## Defect

A gateway serving a request for another zonegroup's bucket can redirect
the client back to itself (Ceph Tracker 64983). In `src/rgw/rgw_op.cc`,
Reef v18.2.8 looks up the bucket's zonegroup. Squid v19.2.0 selects the
local site instead. This affects Squid 19.2.5 and Tentacle 20.2.4.
Tentacle 20.2.5 and Umbrella 21.2.0 select the owner again.

## Procedure

Run `go run ./cmd/experiment run rgw/zonegroup_redirect_endpoint` from
the repository root. Docker must accommodate two single-OSD clusters
running the selected image. Each hosts one zone in a different zonegroup
of the same realm.

Each signed CreateBucket uses an empty body so the receiving gateway
selects its own zonegroup. This also works when Reef forwards an empty
buffer to the metadata master. Both gateways must independently confirm
the resulting ownership through GET ?location.

The two gateways must agree on the committed period and advertise distinct
endpoints. Both must accept the same user. Each owner creates a bucket and
serves a known object. Both gateways must name the owner in the bucket
location response and return NoSuchBucket without a redirect for an absent
bucket.

The client disables redirect following and asks each gateway for the
other group's object and a filtered bucket listing. Each response must
be a 301 with one Location preserving the request path and query.

## Result

- `REPRODUCED` means all four redirects use the receiving endpoint.
- `NOT_REPRODUCED` means all four use the owning endpoint.
- Mixed targets, unknown endpoints, malformed responses and failed
  controls fail the test.

## Not covered

This compares advertised URLs. It does not resolve the internal endpoints,
follow a redirect or exercise multiple endpoints per group.
