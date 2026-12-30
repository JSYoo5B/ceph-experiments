# S3 Select on JSON without the array in the FROM clause

## Defect

`SelectObjectContent` runs an SQL query on an object. For a JSON document the FROM
clause has to be `S3Object[*]`. In Reef 18.2.0 a query with `S3Object` alone
crashes the gateway (Ceph Tracker 62156). Anybody who may read an object can so
stop the service for all.

The report blames the WHERE clause. The source of the S3 Select library, which
Ceph has as a submodule, shows that the FROM clause decides.
`json_object::init_json_processor` in
[s3select.h of v18.2.0](https://github.com/ceph/s3select/blob/874752f9cc931b2b0af52e96bcc147e0239faa14/include/s3select.h)
reads the first part of its path, and there is none without `[*]`. The
[library of v18.2.1](https://github.com/ceph/s3select/blob/9ade26c63ef1016dac868f53270a61e6232be9ba/include/s3select.h)
sets an error in this case.

Reef is corrected in 18.2.1. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rgw/s3select_json_where_crash
```

One cluster with one OSD, one gateway and one object with a small JSON document.

1. As the control, `select * from S3Object[*];` must return the data.
2. The trigger is the query of the report,
   `select * from S3Object where employee.name=raju;`.
3. The test then reads the state and the log of the gateway and gets the object.

## Result

- `REPRODUCED`: the query got no complete answer, and the gateway ended with a
  segmentation fault or an abort in `json_object::init_json_processor`. Which signal
  it is depends on the build.
- `NOT_REPRODUCED`: the query has an answer, with an error or not, and the gateway
  runs and returns the object.
- A crash in another function and any other end of the gateway or the connection fails the
  run.

## Not covered

A query with `S3Object` alone and no WHERE clause. The source says that it crashes
as well, which was not run.
