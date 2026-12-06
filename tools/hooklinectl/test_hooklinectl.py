import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

from hooklinectl import main, send_event


class Handler(BaseHTTPRequestHandler):
    received = []

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        Handler.received.append((self.path, self.headers["Authorization"], body))
        status = 401 if self.headers["Authorization"] == "Bearer bad" else 202
        payload = json.dumps({"code": "unauthorized"} if status == 401 else {"event_id": 1, "deliveries": 2})
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload.encode())

    def log_message(self, *args):
        pass


class HooklinectlTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()
        cls.url = f"http://127.0.0.1:{cls.server.server_port}"

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()

    def setUp(self):
        Handler.received.clear()

    def test_send_event(self):
        status, result = send_event(self.url, "key", "order.paid", {"id": 7}, "abc")
        self.assertEqual((status, result["deliveries"]), (202, 2))
        path, auth, body = Handler.received[0]
        self.assertEqual((path, auth), ("/api/v1/events", "Bearer key"))
        self.assertEqual(body, {"type": "order.paid", "payload": {"id": 7}, "idempotency_key": "abc"})

    def test_exit_code_on_error(self):
        code = main(["send", "--url", self.url, "--key", "bad", "--type", "a.b"])
        self.assertEqual(code, 1)

    def test_rejects_invalid_payload(self):
        with self.assertRaises(SystemExit) as raised:
            main(["send", "--url", self.url, "--key", "k", "--type", "a.b", "--payload", "{"])
        self.assertEqual(raised.exception.code, 2)


if __name__ == "__main__":
    unittest.main()
