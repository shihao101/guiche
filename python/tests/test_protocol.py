import json
import unittest

from guiche_executor.protocol import (
    MAX_REQUEST_BYTES,
    ProtocolError,
    decode_request,
    encode_response,
    handle_request,
)


class ExecutorProtocolTests(unittest.TestCase):
    def test_health_request_is_read_only(self) -> None:
        request = {
            "protocolVersion": "1",
            "requestId": "test-1",
            "operation": "health",
            "payload": {},
        }
        result = handle_request(decode_request(json.dumps(request).encode()))
        decoded = json.loads(encode_response(result))
        self.assertEqual(decoded["status"], "OK")
        self.assertFalse(decoded["result"]["executionEnabled"])

    def test_unknown_operation_is_denied(self) -> None:
        request = {
            "protocolVersion": "1",
            "requestId": "test-2",
            "operation": "shell",
            "payload": {"command": "echo forbidden"},
        }
        result = handle_request(decode_request(json.dumps(request).encode()))
        self.assertEqual(result.status, "DENIED_UNSUPPORTED")

    def test_unknown_envelope_field_is_rejected(self) -> None:
        request = {
            "protocolVersion": "1",
            "requestId": "test-3",
            "operation": "health",
            "payload": {},
            "allowExecution": True,
        }
        with self.assertRaises(ProtocolError):
            decode_request(json.dumps(request).encode())

    def test_oversized_request_is_rejected(self) -> None:
        with self.assertRaises(ProtocolError):
            decode_request(b" " * (MAX_REQUEST_BYTES + 1))

    def test_invalid_utf8_is_rejected(self) -> None:
        with self.assertRaises(ProtocolError):
            decode_request(bytes([255]))


if __name__ == "__main__":
    unittest.main()
