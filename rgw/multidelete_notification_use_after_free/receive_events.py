"""Receives bucket notifications as an HTTP endpoint and answers each after a delay.

Arguments: port, delay in seconds, log. For every event it appends the topic, which is the
path of the request, and the key of the object to the log.
"""
import json
import socketserver
import sys
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

port, delay, log_path = int(sys.argv[1]), float(sys.argv[2]), sys.argv[3]


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        time.sleep(delay)
        with open(log_path, "a") as log:
            for record in json.loads(body)["Records"]:
                print(self.path[1:], record["s3"]["object"]["key"], file=log)
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()


# Python 3.6 in the images of Quincy has no http.server.ThreadingHTTPServer.
class Server(socketserver.ThreadingMixIn, HTTPServer):
    daemon_threads = True


open(log_path, "w").close()
Server(("127.0.0.1", port), Handler).serve_forever()
