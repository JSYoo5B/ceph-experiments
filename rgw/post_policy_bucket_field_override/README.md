# RGW browser upload with a bucket field in the form

## Defect

A browser upload is a form with a signed policy, which can limit it to one
bucket. The bucket is the one in the URL of the request. In the affected versions
a form field with the name `bucket` takes its place, so a form that was signed
for one bucket can write into another bucket of the signer (Ceph Tracker 63004).

`RGWPostObj_ObjStore_S3::get_params` in
[v18.2.0 rgw_rest_s3.cc](https://github.com/ceph/ceph/blob/v18.2.0/src/rgw/rgw_rest_s3.cc)
adds the bucket to the variables of the policy before it reads the form fields,
and a field replaces a variable of the same name.
[v18.2.1](https://github.com/ceph/ceph/blob/v18.2.1/src/rgw/rgw_rest_s3.cc) adds
the bucket after the fields.

Quincy is corrected in 17.2.7 and Reef in 18.2.1.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/post_policy_bucket_field_override
```

One cluster with one OSD and one gateway. One user owns all buckets. The policy of
every form requires one bucket and allows every key. Each form has buckets of its own.

1. As controls, a form must store its object in the bucket of its policy, and it must
   get `403 AccessDenied` from another one.
2. The trigger is a form for another bucket with the additional field `bucket`,
   which names the one of the policy.

After each form the test looks for the object in the bucket of the URL.

## Result

- `REPRODUCED`: the form answered 204, and the other bucket has the object.
- `NOT_REPRODUCED`: the form got `403 AccessDenied`, and the other bucket does
  not have the object.
- Any other answer and one that contradicts the bucket fail the run.

## Not covered

Forms with a version 4 signature, whose policy goes through the same check.
