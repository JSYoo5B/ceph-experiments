"""Reads the metadata and the files of a subvolume.

Arguments: filesystem, path of the live directory, path of the same directory in a snapshot.
Prints the main section of the metadata file, whether the live directory exists, and the
SHA-256 of the file "data" in both directories, or the name of the error of its open or read.
"""
import configparser
import errno
import hashlib
import json
import os
import posixpath
import sys

import cephfs

filesystem, live, saved = sys.argv[1:]
subvolume = posixpath.dirname(live)


def content(path):
    fd = fs.open(path, os.O_RDONLY, 0)
    try:
        data = b""
        while True:
            chunk = fs.read(fd, len(data), 1 << 20)
            if not chunk:
                return data
            data += chunk
    finally:
        fs.close(fd)


def digest(path):
    try:
        return hashlib.sha256(content(path)).hexdigest()
    except cephfs.Error as error:
        return errno.errorcode[error.errno]


def names(path):
    found = []
    handle = fs.opendir(path)
    entry = fs.readdir(handle)
    while entry:
        found.append(entry.d_name.decode())
        entry = fs.readdir(handle)
    fs.closedir(handle)
    return found


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
metadata = configparser.ConfigParser(interpolation=None)
metadata.read_string(content(subvolume + "/.meta").decode())
result = {
    "metadata": {name: metadata["GLOBAL"].get(name, "missing") for name in ("version", "type", "state", "path")},
    "live_directory": posixpath.basename(live) in names(subvolume),
    "live_file": digest(live + "/data"),
    "snapshot_file": digest(saved + "/data"),
}
fs.unmount()
fs.shutdown()
print(json.dumps(result))
