"""受控执行器的严格 JSON 协议解析。

此模块只负责验证请求信封，不提供任意命令执行接口。
未知操作默认拒绝。
"""

from __future__ import annotations

import json
from dataclasses import dataclass
from typing import Any

MAX_REQUEST_BYTES = 1_048_576
PROTOCOL_VERSION = "1"


class ProtocolError(ValueError):
    """请求不符合执行器协议。"""


@dataclass(frozen=True, slots=True)
class ExecutorRequest:
    protocol_version: str
    request_id: str
    operation: str
    payload: dict[str, Any]


@dataclass(frozen=True, slots=True)
class ExecutorResponse:
    protocol_version: str
    request_id: str
    status: str
    result: dict[str, Any]


def decode_request(raw: bytes) -> ExecutorRequest:
    if not raw:
        raise ProtocolError("empty request")
    if len(raw) > MAX_REQUEST_BYTES:
        raise ProtocolError("request exceeds maximum size")

    try:
        value = json.loads(raw.decode("utf-8"))
    except (UnicodeDecodeError, json.JSONDecodeError) as exc:
        raise ProtocolError("request must be valid UTF-8 JSON") from exc

    if not isinstance(value, dict):
        raise ProtocolError("request envelope must be an object")

    expected = {"protocolVersion", "requestId", "operation", "payload"}
    if set(value) != expected:
        raise ProtocolError("request envelope has missing or unknown fields")

    version = value["protocolVersion"]
    request_id = value["requestId"]
    operation = value["operation"]
    payload = value["payload"]

    if version != PROTOCOL_VERSION:
        raise ProtocolError("unsupported protocol version")
    if not isinstance(request_id, str) or not request_id or len(request_id) > 128:
        raise ProtocolError("invalid requestId")
    if not isinstance(operation, str) or not operation or len(operation) > 96:
        raise ProtocolError("invalid operation")
    if not isinstance(payload, dict):
        raise ProtocolError("payload must be an object")

    return ExecutorRequest(
        protocol_version=version,
        request_id=request_id,
        operation=operation,
        payload=payload,
    )


def handle_request(request: ExecutorRequest) -> ExecutorResponse:
    """仅处理无副作用的健康检查，其余操作全部拒绝。"""
    if request.operation == "health":
        if request.payload:
            raise ProtocolError("health operation does not accept payload fields")
        return ExecutorResponse(
            protocol_version=PROTOCOL_VERSION,
            request_id=request.request_id,
            status="OK",
            result={"executor": "available", "executionEnabled": False},
        )

    return ExecutorResponse(
        protocol_version=PROTOCOL_VERSION,
        request_id=request.request_id,
        status="DENIED_UNSUPPORTED",
        result={"reason": "operation is not registered in the executor"},
    )


def encode_response(response: ExecutorResponse) -> bytes:
    envelope = {
        "protocolVersion": response.protocol_version,
        "requestId": response.request_id,
        "status": response.status,
        "result": response.result,
    }
    return json.dumps(envelope, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
