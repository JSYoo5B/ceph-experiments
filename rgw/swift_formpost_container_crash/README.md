# RGW Swift form upload to a container

## Defect

The Swift API takes uploads as a signed HTML form (FormPost). The form goes to
the URL of a container, which can end in a prefix for the names of the files. In
the affected versions a form without a prefix crashes radosgw
(Ceph Tracker 57802).

`RGWFormPost::init` in
[v17.2.6 rgw_rest_swift.cc](https://github.com/ceph/ceph/blob/v17.2.6/src/rgw/rgw_rest_swift.cc)
takes the prefix from the object of the request without a check that there is
one. This comes before the check of the signature.
[v17.2.7](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_rest_swift.cc)
leaves the prefix empty.

Quincy is corrected in 17.2.7, and Reef has the correction from its first
release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/swift_formpost_container_crash
```

One cluster with one OSD and one gateway with `rgw_swift_account_in_url`. A Swift
user in a tenant of the same name has a key for signatures and one container.
Without this option the gateway does not find the owner of the container for any
form.

1. As the control, a signed form to the container with a prefix must upload its
   file, and the list of the container must have it under the prefix and the
   name of the file.
2. The trigger is the same form, signed for and sent to the container without a
   prefix.
3. The test then reads the state and the log of the gateway container and
   lists the container.

## Result

- `REPRODUCED`: the form got no answer, the gateway ended, and its log reports a
  segmentation fault.
- `NOT_REPRODUCED`: the form uploaded the file under its name, or the gateway
  refused it and stored nothing.
- A gateway that ended for another reason, a lost connection to a running one and
  an answer that contradicts the container fail the run.

## Not covered

A form with a wrong signature or without one. The test does not restart the
crashed gateway.
