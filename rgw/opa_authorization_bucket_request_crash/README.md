# RGW OPA authorization of a request without an object

## Defect

With `rgw_use_opa_authz` the gateway asks an Open Policy Agent (OPA) server
whether it may serve a request. In the affected versions radosgw crashes when it
asks about a request that names no object, such as the list of buckets
(Ceph Tracker 55286).

`rgw_opa_authorize` in
[v17.2.3 rgw_opa.cc](https://github.com/ceph/ceph/blob/v17.2.3/src/rgw/rgw_opa.cc)
writes the name of the object and the information of the bucket into the question
without a check that the request has them.
[v17.2.4](https://github.com/ceph/ceph/blob/v17.2.4/src/rgw/rgw_opa.cc) leaves out
what is missing.

Quincy is corrected in 17.2.4, and Reef has the correction from its first
release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/opa_authorization_bucket_request_crash
```

One cluster with one OSD, one gateway and one bucket with an object.
[opa_server.py](opa_server.py) runs in the container of the gateway, allows every
request and logs its method and URI.

1. As a control, the list of buckets must succeed without OPA.
2. The test turns on `rgw_use_opa_authz`. As a control, a GET of the object must
   succeed and the server must have been asked about it.
3. The trigger is the list of buckets. If the gateway survives it, the user also
   creates a bucket.
4. The test then reads the state and the log of the gateway container.

## Result

- `REPRODUCED`: one of the requests got no answer, the gateway ended, and its log
  reports a segmentation fault.
- `NOT_REPRODUCED`: both requests succeeded, and the server was asked about both.
- A gateway that ended for another reason, a lost connection to a running one, a
  refused request and one without a question to the server fail the run.

## Not covered

A real OPA server and a refusal by it. The creation of a bucket is not reached
where the list of buckets already ends the gateway. The test does not restart the
crashed gateway.
