# Tags of a multipart upload

## Defect

A client can give the tags of an object when it starts a multipart upload. The
affected versions store them in a form that they cannot read (Ceph Tracker 74917).
The owner gets no tags back, and a policy that denies access to objects with a tag
does not deny it.

`RGWInitMultipart::execute` in
[v19.2.3 rgw_op.cc](https://github.com/ceph/ceph/blob/v19.2.3/src/rgw/rgw_op.cc)
stores the text of the header.
[v19.2.4](https://github.com/ceph/ceph/blob/v19.2.4/src/rgw/rgw_op.cc) encodes the
tags like for an upload in a single request.

Quincy and Reef have no correction. Squid is corrected in 19.2.4, and Tentacle has
the correction from its first release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multipart_object_tags_unreadable
```

One cluster with one OSD and one gateway. Each upload goes to a bucket of its own, whose
policy lets a user read all objects except those with the tag `classification=secret`.

1. As controls, the owner uploads an object without tags and one with this tag in
   single requests. The owner must get the tag back, and the user must only be able
   to read the object without it.
2. The trigger is a multipart upload with the same tag.

## Result

- `REPRODUCED`: the owner gets no tags for the multipart upload, and the user can read
  it.
- `NOT_REPRODUCED`: the owner gets the tag, and the user gets `AccessDenied`.
- Any other combination fails the run.

## Not covered

Lifecycle rules with a tag, and objects that an affected version stored before an
upgrade.
