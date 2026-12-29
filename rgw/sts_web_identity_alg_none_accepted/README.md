# Unsigned web identity token

## Defect

`AssumeRoleWithWebIdentity` gives temporary credentials to the owner of a token that an
OpenID Connect provider has signed. The header of the token names the algorithm of the
signature. The affected versions accept a token without a signature if this name is `none`
(Ceph Tracker 68836).

`WebTokenEngine::validate_signature` in
[v18.2.4 rgw_rest_sts.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/rgw_rest_sts.cc)
refuses HMAC and checks the signature for each algorithm that it knows. For any other name
it ends without an error.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/rgw/rgw_rest_sts.cc) refuses the
token.

Quincy has no correction. Reef is corrected in 18.2.5 and Squid in 19.2.3.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/sts_web_identity_alg_none_accepted
```

One cluster with one OSD and one gateway with the STS API. A web server in the client
container serves the documents of the OpenID Connect provider over HTTP. The test creates
the key of the provider, registers the provider with the thumbprint of its certificate,
and creates a role that trusts one subject and may read one bucket.

1. As controls, a token with a signature of the key must give credentials that read an
   object, and a token with the signature of another token must be refused.
2. The trigger is a token with the same claims, the algorithm `none` and no signature. The
   test reads the object with the credentials, if there are any.

## Result

- `REPRODUCED`: the gateway gives credentials for the token, and they read the object.
- `NOT_REPRODUCED`: the gateway refuses the token with the status 403.
- Any other answer fails the run.

## Not covered

Providers that use HTTPS.
