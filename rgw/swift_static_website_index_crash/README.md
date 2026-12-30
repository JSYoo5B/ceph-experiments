# Index page of an RGW Swift static website

## Defect

A Swift container with `X-Container-Meta-Web-Index` is a static website: an
anonymous GET of the container returns its index page. In the affected versions
this request crashes radosgw (Ceph Tracker 56029).

`RGWSwiftWebsiteHandler::get_ws_index_op` in
[v18.2.2 rgw_rest_swift.cc](https://github.com/ceph/ceph/blob/v18.2.2/src/rgw/rgw_rest_swift.cc)
changes the object of the request to the page, but does not give it the bucket.
The gateway then reads the attributes of an object without a bucket.
[v18.2.4](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/rgw_rest_swift.cc)
sets the bucket.

Quincy is corrected in 17.2.4 and Reef in 18.2.4.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/swift_static_website_index_crash
```

One cluster with one OSD and one gateway. A Swift user has a container that
everybody may read, with the page `index.html`.

1. As controls, an anonymous GET of the page under its name must return it, and
   one of the container without the index setting must get an answer.
2. The user sets `X-Container-Meta-Web-Index` to `index.html`.
3. The trigger is an anonymous GET of the container with a slash at the end.
4. The test then reads the state and the log of the gateway container and gets
   the page under its name.

## Result

- `REPRODUCED`: the request got no answer, the gateway ended, and its log reports
  a segmentation fault.
- `NOT_REPRODUCED`: the container returned the page.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

Index pages of pseudo directories in a container, listings and error pages. The
test does not restart the crashed gateway.
