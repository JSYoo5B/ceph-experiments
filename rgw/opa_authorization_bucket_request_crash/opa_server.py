"""An OPA server that allows every request and logs what it was asked.

It writes one JSON line per request to the file argv[1]. The input has the keys
of the user, so only the method and the URI are logged.
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        asked = json.loads(body)["input"]
        with open(sys.argv[1], "a") as log:
            print(json.dumps({"method": asked["method"], "uri": asked["decoded_uri"]}), file=log)
        answer = b'{"result": true}'
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(answer)))
        self.end_headers()
        self.wfile.write(answer)


server = HTTPServer(("127.0.0.1", 8181), Handler)
# The test waits for this file, so it must not exist before the server listens.
open(sys.argv[1], "w").close()
server.serve_forever()
