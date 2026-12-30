# Access keys from a Reef master

## Defect

Squid can disable single access keys. An older master zone knows nothing about this and
sends its users without such a flag. Squid 19.2.0 then stores the S3 access keys of these
users as inactive (Ceph Tracker 68985), and nobody can use them in this zone.

`RGWAccessKey::decode_json` in
[v19.2.0 rgw_common.cc](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_common.cc)
sets the flag to false if it is missing.
[v19.2.1](https://github.com/ceph/ceph/blob/v19.2.1/src/rgw/rgw_common.cc) then leaves the
default, which is true. This is only for S3 keys.

Quincy and Reef have no such flag. For S3 keys, Squid is corrected in 19.2.1, and Tentacle
has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/synced_access_keys_become_inactive
```

Three clusters with one OSD and one zone each. All of them always run 18.2.8. Only the
gateway of the zone `secondary` runs the version under test. This zone joins the realm
last.

1. The test creates a user in `master` and waits until the other zones have it.
2. As controls, a request with the key of this user must succeed in `master` and in
   `witness`.
3. The trigger is the same request in `secondary`. The test also reads the user there.

## Result

- `REPRODUCED`: the key is inactive in `secondary`, and the request fails with 403.
- `NOT_REPRODUCED`: the key is not inactive, and the request succeeds.
- Any other combination fails the run.

## Not covered

Swift keys. The overload of `decode_json` for them still sets a missing flag to false in
19.2.1, 19.2.9 and 20.2.0, so the correction does not reach them. This is read from the
source and was not run.

A Quincy master, a zone whose cluster runs the version under test too, and keys that were
stored as inactive before an upgrade to 19.2.1.
