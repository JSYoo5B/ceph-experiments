# Redirects across RGW zonegroups

A gateway serving a request for another zonegroup's bucket can redirect
the client back to itself (Ceph Tracker 64983). In `src/rgw/rgw_op.cc`,
Reef v18.2.8 looks up the bucket's zonegroup. Squid v19.2.0 selects the
local site instead. This affects Squid 19.2.5 and Tentacle 20.2.4.
Tentacle 20.2.5 and Umbrella 21.2.0 select the owner again.

The two-way control requires a signed CreateBucket with a LocationConstraint
through the non-master gateway. In Reef v18.2.8,
`src/rgw/driver/rados/rgw_sal_rados.cc` forwards an empty buffer to the
metadata master. Quincy v17.2.8 does the same in `src/rgw/rgw_sal_rados.cc`.
This prevents the control from running on those pre-regression releases.
The forwarding change in Squid v19.2.3 comes after the redirect regression.

Run `go run ./cmd/experiment run rgw_zonegroup_redirect_endpoint` from
the repository root. Docker must accommodate two single-OSD clusters
running the selected image. Each hosts one zone in a different zonegroup
of the same realm.

The two gateways must agree on the committed period and advertise distinct
endpoints. Both must accept the same user. Each owner creates a bucket and
serves a known object. Both gateways must name the owner in the bucket
location response and return NoSuchBucket without a redirect for an absent
bucket.

The client disables redirect following and asks each gateway for the
other group's object and a filtered bucket listing. Each response must
be a 301 with one Location preserving the request path and query.

- `REPRODUCED` means all four redirects use the receiving endpoint.
- `NOT_REPRODUCED` means all four use the owning endpoint.
- Mixed targets, unknown endpoints, malformed responses and failed
  controls fail the test.

This compares advertised URLs. It does not resolve the internal endpoints,
follow a redirect or exercise multiple endpoints per group.
