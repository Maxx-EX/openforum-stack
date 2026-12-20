"""Digest bot — a minimal OpenForum server-side plugin.

No native SDK is required: OpenForum POSTs events to the `entry` URL declared in
plugin.json, signed with HMAC-SHA256. The plugin keeps a short in-memory buffer
and can push a digest back through the notification API.

Run:  python app.py        # listens on :9100
"""
import hashlib
import hmac
import json
import os
from http.server import BaseHTTPRequestHandler, HTTPServer

SECRET = os.environ.get("OF_PLUGIN_SECRET", "change-me")
OPENFORUM = os.environ.get("OF_BASE_URL", "http://localhost:8080")
TOKEN = os.environ.get("OF_API_TOKEN", "")
BUFFER: list[dict] = []


def verify(body: bytes, signature: str) -> bool:
    want = hmac.new(SECRET.encode(), body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(want, signature or "")


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):  # noqa: N802
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length)
        if not verify(body, self.headers.get("X-OpenForum-Signature", "")):
            self.send_response(401)
            self.end_headers()
            return
        event = json.loads(body or b"{}")
        if event.get("type") == "post.created":
            BUFFER.append(event["data"])
            print("queued post", event["data"].get("id"), "buffer:", len(BUFFER))
        self.send_response(204)
        self.end_headers()

    def do_GET(self):  # noqa: N802
        if self.path != "/health":
            self.send_response(404)
            self.end_headers()
            return
        payload = json.dumps({"ok": True, "queued": len(BUFFER)}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    print(f"digest-bot listening on :9100 → {OPENFORUM}")
    HTTPServer(("127.0.0.1", 9100), Handler).serve_forever()
