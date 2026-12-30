# RGW CopyObject with preconditions on the source

## Defect

`CopyObject` takes conditions on the source object in the headers
`x-amz-copy-source-if-match`, `x-amz-copy-source-if-none-match` and two similar
ones for its modification time. If a condition does not hold, the copy must fail
and leave the destination. The affected versions ignore the headers and copy
anyway (Ceph Tracker 53945).

`RGWCopyObj_ObjStore_S3::get_params` in
[v17.2.7 rgw_rest_s3.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_rest_s3.cc)
looks for the names without the word `source`, such as `x-amz-copy-if-match`.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_rest_s3.cc) looks
for the right ones.

Quincy has the defect from 17.2.0 to 17.2.7, and Reef has the correction from
18.2.0. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/copy_source_preconditions_ignored
```

One cluster with one OSD, one gateway and one bucket. Each copy goes over an
existing object with other bytes.

1. As the control, a copy with the ETag of the source in
   `x-amz-copy-source-if-match` must replace its destination.
2. The first trigger is a copy with another ETag in this header.
3. The second trigger is a copy with the ETag of the source in
   `x-amz-copy-source-if-none-match`.

After each copy the test reads the destination.

## Result

- `REPRODUCED`: both copies answered 200 and replaced their destination.
- `NOT_REPRODUCED`: both copies were refused, and their destinations are
  unchanged. The first one must answer `412 PreconditionFailed`. The second one
  may also answer `304 NotModified`, as RGW does, although S3 answers 412.
- One copy without the other, an answer that contradicts the destination and any
  other error fail the run.

## Not covered

The two conditions on the modification time and the conditions of
`UploadPartCopy`.
