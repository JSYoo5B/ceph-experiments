# Objects with the keys . and .. in the other zone

## Defect

S3 allows the keys `.` and `..`. In the affected versions RGW stores such objects,
but does not replicate them to the other zones (Ceph Tracker 64366). The upload
succeeds, and the objects only exist in one zone.

The other zone gets an object with a request whose path ends with its key. The HTTP
library of the gateway resolves `.` and `..` in a path like a file system does,
which leaves the path of the bucket or of the service.
[v18.2.5 rgw_http_client.cc](https://github.com/ceph/ceph/blob/v18.2.5/src/rgw/rgw_http_client.cc)
sets `CURLOPT_PATH_AS_IS`, which turns this off.
[v18.2.4](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/rgw_http_client.cc)
does not.

Quincy has no correction. Reef is corrected in 18.2.5, and Squid has the
correction from its first release. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rgw/dot_keys_not_replicated
```

Two clusters with one OSD and one gateway each are the zones `first` and `second`
of one zonegroup. The client of the test sends paths as they are.

1. The trigger is the upload of the objects `.` and `..` to the first zone, followed
   by one with an ordinary key.
2. As controls, the first zone must return all three objects with their data, and
   the ordinary one must arrive in the second zone within five minutes.
3. The other two get two minutes more to arrive.

## Result

- `REPRODUCED`: the second zone answers `404` for both objects.
- `NOT_REPRODUCED`: the second zone returns all objects with their data.
- Any other combination fails the run.

## Not covered

Keys that have `.` or `..` as a part between slashes. The bucket is new, so its objects can
arrive by the full sync or by the incremental sync. The test does not tell these apart.
