"""Evicts the client argv[2] of the filesystem argv[1] through the Dashboard.

The file argv[3] has the URL and the account of the Dashboard. Prints the IDs of the
clients that the Dashboard lists before.
"""
import json
import ssl
import sys
import urllib.request

with open(sys.argv[3]) as access_file:
    access = json.load(access_file)
# The certificate is a new one of the test.
context = ssl.create_default_context()
context.check_hostname, context.verify_mode = False, ssl.CERT_NONE
token = None


def call(method, path, body=None):
    headers = {"Accept": "application/vnd.ceph.api.v1.0+json", "Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    request = urllib.request.Request(access["url"].rstrip("/") + path, method=method, headers=headers,
                                     data=None if body is None else json.dumps(body).encode())
    with urllib.request.urlopen(request, context=context, timeout=60) as response:
        return json.loads(response.read().decode() or "null")


token = call("POST", "/api/auth", {"username": access["username"], "password": access["password"]})["token"]
filesystem = next(f["id"] for f in call("GET", "/api/cephfs") if f["mdsmap"]["fs_name"] == sys.argv[1])
clients = call("GET", "/api/cephfs/%d/clients" % filesystem)["data"]
call("DELETE", "/api/cephfs/%d/client/%s" % (filesystem, sys.argv[2]))
print(json.dumps(sorted(c["id"] for c in clients)))
