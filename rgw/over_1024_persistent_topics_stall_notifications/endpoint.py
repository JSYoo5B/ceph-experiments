"""An endpoint for bucket notifications.

It appends the key of the object to the file argv[1] for every event.
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        with open(sys.argv[1], "a") as log:
            for record in json.loads(body)["Records"]:
                print(record["s3"]["object"]["key"], file=log)
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()


open(sys.argv[1], "w").close()
HTTPServer(("0.0.0.0", 8181), Handler).serve_forever()
