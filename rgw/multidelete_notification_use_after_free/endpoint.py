"""An endpoint for bucket notifications that answers after a second.

It appends the topic in the path and the key of the object to the file argv[1]
for every event.
"""
import json
import socketserver
import sys
import time
from http.server import BaseHTTPRequestHandler, HTTPServer


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        time.sleep(1)
        with open(sys.argv[1], "a") as log:
            for record in json.loads(body)["Records"]:
                print(self.path[1:], record["s3"]["object"]["key"], file=log)
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()


# Python 3.6 in the images of Quincy has no http.server.ThreadingHTTPServer.
class Server(socketserver.ThreadingMixIn, HTTPServer):
    daemon_threads = True


open(sys.argv[1], "w").close()
Server(("127.0.0.1", 8181), Handler).serve_forever()
