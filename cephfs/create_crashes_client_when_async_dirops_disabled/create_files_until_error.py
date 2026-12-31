"""Creates files until one fails. Prints the number of files and the name of the error.

Arguments: beginning of the paths, number of files.
"""
import errno
import json
import os
import sys

prefix, count = sys.argv[1], int(sys.argv[2])
report = {"Created": 0, "Error": ""}
try:
    for i in range(count):
        os.close(os.open("%s-%d" % (prefix, i), os.O_CREAT | os.O_EXCL | os.O_WRONLY))
        report["Created"] += 1
except OSError as error:
    report["Error"] = errno.errorcode[error.errno]
print(json.dumps(report))
