# Wildcards in RGW policy resources

## Defect

A star in the resource of a bucket policy stands for any characters. In the
affected versions a pattern such as `*.js` does not match `test.1.js`. A Deny
statement with such a pattern is then skipped, and the request is allowed
(Ceph Tracker 62292).

`match_wildcards` in
[v18.2.4 rgw_string.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/rgw_string.cc)
ends the star at the first character that equals the next one in the pattern,
here the first dot, and does not try a later one.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/rgw/rgw_string.cc) uses
`fnmatch` of the C library.

Quincy is corrected in 17.2.8 and Reef in 18.2.5.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/policy_wildcard_no_backtracking
```

One cluster with one OSD and one gateway. Each upload goes to a bucket of its own,
whose policy denies `s3:PutObject` to everybody for `*.js`.

1. As controls, the owner must be refused for `test.js` and must be able to store
   `test.txt`.
2. The trigger is an upload of `test.1.js` by the owner.

After each upload the test gets the object.

## Result

- `REPRODUCED`: the upload of `test.1.js` succeeded, and the object exists.
- `NOT_REPRODUCED`: the upload answered `403 AccessDenied`, and there is no
  object.
- An answer that contradicts the bucket and any other error fail the run.

## Not covered

Wildcards in actions and conditions, which use the same matcher, and the question
mark.
