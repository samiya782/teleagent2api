"""Offline regression tests. No interaction with the installed desktop client."""
import http.client
import json
import threading
import unittest
from unittest.mock import patch
import app


class BridgeTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = app.make_server()
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()
        cls.thread.join()

    def setUp(self):
        stub = patch("app.desktop", return_value={"answer": "627"})
        self.worker = stub.start()
        self.addCleanup(stub.stop)

    def call(self, path="/api/ask", prompt="测试", method="POST", **extra):
        headers = {"Origin": "http://" + self.server.host, "X-Session": self.server.key,
                   "Content-Type": "application/json"}
        headers.update(extra)
        conn = http.client.HTTPConnection(*self.server.server_address, timeout=4)
        try:
            body = json.dumps({"prompt": prompt}) if method == "POST" else None
            conn.request(method, path, body=body, headers=headers)
            response = conn.getresponse()
            return response.status, response.read()
        finally:
            conn.close()

    def test_pages_only(self):
        self.assertEqual(self.call("/", method="GET")[0], 200)
        self.assertEqual(self.call("/app.js", method="GET")[0], 200)
        self.assertEqual(self.call("/desktop.py", method="GET")[0], 404)
        self.assertEqual(self.call("/api/launch", method="GET")[0], 404)
        self.worker.assert_not_called()

    def test_reject_foreign_requests(self):
        for headers in ({"Origin": "null"}, {"Origin": "http://example.invalid"},
                        {"X-Session": ""}, {"X-Session": "wrong"}, {"Host": "other.invalid"}):
            self.assertEqual(self.call(**headers)[0], 403)
        self.worker.assert_not_called()

    def test_invalid_prompt(self):
        for bad in (" ", "太" * 1001, None, [], "hi\x00"):
            self.assertEqual(self.call(prompt=bad)[0], 400)
        self.worker.assert_not_called()

    def test_only_known_actions(self):
        self.assertEqual(self.call("/api/unknown")[0], 404)
        self.worker.assert_not_called()
        for action in ("status", "launch"):
            self.assertEqual(self.call("/api/" + action)[0], 200)
            self.worker.assert_called_with({"action": action})

    def test_single_submit(self):
        status, payload = self.call(prompt=" 第一行\r\n第二行 ")
        self.assertEqual((status, json.loads(payload)["answer"]), (200, "627"))
        self.worker.assert_called_once_with({"action": "ask", "prompt": "第一行 第二行"})

    def test_busy_and_failure_do_not_resend(self):
        with app.BUSY:
            self.assertEqual(self.call()[0], 409)
        self.worker.assert_not_called()
        self.worker.return_value = {"error": "状态未知"}
        self.assertEqual(self.call()[0], 502)
        self.worker.assert_called_once()


if __name__ == "__main__":
    unittest.main()
