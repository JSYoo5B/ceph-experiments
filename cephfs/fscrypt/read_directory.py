"""Reads every entry of a directory and looks up other names in it. Prints a JSON object with
the metadata of each entry, its content or target or the errno, and with the errno of each
lookup. Names and contents are in hexadecimal digits, because an encrypted one can be any
bytes.

Arguments: directory, names to look up.
"""
import json
import os
import stat
import sys

directory, *lookups = sys.argv[1:]


def entry(path):
    status = os.lstat(path)
    item = {"name": os.path.basename(path).hex(), "mode": status.st_mode, "size": status.st_size,
            "ino": status.st_ino, "mtime_ns": status.st_mtime_ns}
    try:
        if stat.S_ISREG(status.st_mode):
            with open(path, "rb") as f:
                item["data"] = f.read().hex()
        elif stat.S_ISLNK(status.st_mode):
            item["target"] = os.fsencode(os.readlink(path)).hex()
        elif stat.S_ISDIR(status.st_mode):
            item["children"] = len(os.listdir(path))
    except OSError as error:
        item["errno"] = error.errno
    return item


def lookup(name):
    try:
        os.lstat(os.path.join(directory, name))
        return 0
    except OSError as error:
        return error.errno


names = sorted(os.listdir(os.fsencode(directory)))
found = {name: lookup(name) for name in lookups}
print(json.dumps({"entries": [entry(os.path.join(os.fsencode(directory), name)) for name in names],
                  "lookups": found}))
