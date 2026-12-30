# RGW CORS rule with a wildcard and a space

## Defect

The origin of a CORS rule can have a star as a wildcard. A user can also store a
rule whose origin is a star and a space, and the gateway must only find that it
matches no origin. In the affected versions the next request with an `Origin`
header crashes radosgw (Ceph Tracker 64953).

`is_string_in_set` in
[v18.2.2 rgw_cors.cc](https://github.com/ceph/ceph/blob/v18.2.2/src/rgw/rgw_cors.cc)
splits the origin at the star and at spaces and reads the first part. This origin
has none, so the function reads the first element of an empty list.
[v18.2.4](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/rgw_cors.cc) tests
whether there is a part.

Quincy is corrected in 17.2.8 and Reef in 18.2.4.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/cors_wildcard_space_crash
```

One cluster with one OSD, one gateway and one bucket with an object that everybody
may read.

1. As a control, a preflight request (`OPTIONS` with `Origin` and
   `Access-Control-Request-Method`) must be allowed under a rule for `http://*`.
2. The rule is replaced with one for `* `, and the gateway must return it with the
   space. As a control, a GET without an origin must still succeed.
3. The trigger is the same preflight request.
4. The test then reads the state and the log of the gateway container and gets
   the object again.

## Result

- `REPRODUCED`: the preflight got no answer, the gateway ended, and its log
  reports a segmentation fault or an abort. What an empty list returns is
  undefined, so both can follow.
- `NOT_REPRODUCED`: the gateway allowed or refused the preflight and still serves
  the object.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

The allowed headers of a rule, which go through the same function. The test does
not restart the crashed gateway.
