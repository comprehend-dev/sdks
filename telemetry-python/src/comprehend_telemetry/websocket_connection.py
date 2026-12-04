"""WebSocket connection for comprehend.dev telemetry ingestion V2."""

import json
import math
import os
import random
import threading
import time
import uuid
from collections import OrderedDict
from typing import Dict, Optional, Callable, List, Any

import websocket

from .wire_protocol import (
    InitMessage,
    StartProcessContextMessage,
    AttributeType,
    CustomMetricSpecification,
    InitAck,
    serialize_message,
    parse_custom_metric_spec,
)

INGESTION_ENDPOINT = os.environ.get(
    'COMPREHEND_INGESTION_ENDPOINT', 'wss://ingestion.comprehend.dev'
)

SDK_NAME = 'comprehend-telemetry'

MAX_PENDING_MESSAGES = 2048
MAX_PENDING_SIZE = 16 * 1024 * 1024
# Entities and interactions are sent once per process, so one dropped here takes every observation
# about it with it. They get a store of their own that telemetry cannot push them out of; its
# bound only guards against something absurd.
MAX_PENDING_OBSERVED = 10_000
MAX_PENDING_OBSERVED_SIZE = 4 * 1024 * 1024

# A close after this long on an authorized connection starts the backoff over.
STABLE_CONNECTION_SECONDS = 30.0


def _sdk_version() -> str:
    try:
        from importlib.metadata import version
        return version(SDK_NAME)
    except Exception:
        return 'unknown'


def reconnect_delay(attempt: int, close_code: Optional[int], rand: Optional[Callable[[], float]] = None) -> float:
    """Seconds to wait before reconnect attempt `attempt` (0 for the first): doubling up to a cap,
    and half of it random, so hosts that lost the connection together do not all come back at once.
    A refused key or init waits much longer: retrying soon cannot change the answer. Still not
    longer than ten minutes, since a broken ingestion refuses too, and hosts should be back soon
    after it is fixed."""
    refused = close_code in (1008, 1002)
    base = 60.0 if refused else 1.0
    cap = 10 * 60.0 if refused else 60.0
    delay = min(cap, base * 2 ** min(attempt, 20))
    return delay / 2 + (rand or random.random)() * delay / 2


class PendingMessages:
    """Messages sent but not yet acknowledged, kept to send again after a reconnect, oldest first.

    Bounded by count and by size: while ingestion is unreachable the host keeps producing
    telemetry, and holding all of it would grow the application's memory without limit. Losing
    the oldest telemetry is the lesser harm."""

    def __init__(self, max_messages: int, max_size: int):
        self._max_messages = max_messages
        self._max_size = max_size
        # key -> the message as sent, serialized once
        self._entries: 'OrderedDict[str, str]' = OrderedDict()
        self._size = 0
        # Added to from the application's threads, acked and replayed from the socket's
        self._lock = threading.Lock()

    def add(self, key: str, serialized: str) -> int:
        """Adds a message; returns how many of the oldest ones were dropped to make room."""
        with self._lock:
            self._remove(key)
            self._entries[key] = serialized
            self._size += len(serialized)
            dropped = 0
            while len(self._entries) > self._max_messages or self._size > self._max_size:
                oldest = next(iter(self._entries))
                self._remove(oldest)
                dropped += 1
            return dropped

    def ack(self, key: str) -> None:
        with self._lock:
            self._remove(key)

    def values(self) -> List[str]:
        with self._lock:
            return list(self._entries.values())

    def __len__(self) -> int:
        return len(self._entries)

    def _remove(self, key: str) -> None:
        serialized = self._entries.pop(key, None)
        if serialized is not None:
            self._size -= len(serialized)


class WebSocketConnection:
    """WebSocket connection with automatic reconnection and message acknowledgment."""

    def __init__(
        self,
        organization: str,
        token: str,
        logger: Optional[Callable[[str], None]] = None,
        on_authorized: Optional[Callable[[InitAck], None]] = None,
        on_custom_metric_change: Optional[Callable[[List[CustomMetricSpecification]], None]] = None,
    ):
        self.organization = organization
        self.token = token
        self.logger = logger
        self._on_authorized = on_authorized
        self._on_custom_metric_change = on_custom_metric_change

        # Everything sent and not acked yet, except contexts: those are started afresh on each connection.
        # Entities and interactions (keyed by hash) are replayed first, so they come before the
        # observations about them.
        self.pending_observed = PendingMessages(MAX_PENDING_OBSERVED, MAX_PENDING_OBSERVED_SIZE)
        self.pending = PendingMessages(MAX_PENDING_MESSAGES, MAX_PENDING_SIZE)
        self._dropped_observed = 0
        self._dropped_messages = 0

        self.socket: Optional[websocket.WebSocketApp] = None
        self._reconnect_attempt = 0
        self._authorized_at: Optional[float] = None
        self.should_reconnect = True
        self.authorized = False
        self._connection_thread: Optional[threading.Thread] = None
        self._reconnect_timer: Optional[threading.Timer] = None

        self._process_context: Optional[Dict[str, Any]] = None
        self.ingestion_id: str = str(uuid.uuid4())

        self._seq = 1
        self._seq_lock = threading.Lock()

        self._connect()

    def next_seq(self) -> int:
        with self._seq_lock:
            seq = self._seq
            self._seq += 1
            return seq

    def _log(self, message: str) -> None:
        if self.logger:
            self.logger(message)

    def _connect(self) -> None:
        websocket_url = f"{INGESTION_ENDPOINT}/{self.organization}/observations"
        self._log(f"Attempting to connect to {websocket_url}...")

        self.socket = websocket.WebSocketApp(
            websocket_url,
            on_open=self._on_open,
            on_message=self._on_message,
            on_close=self._on_close,
            on_error=self._on_error
        )

        self._connection_thread = threading.Thread(
            target=self._run_connection,
            daemon=True
        )
        self._connection_thread.start()

    def _run_connection(self) -> None:
        try:
            self.socket.run_forever()
        except Exception as e:
            self._log(f"WebSocket connection error: {e}")

    def _on_open(self, ws: websocket.WebSocketApp) -> None:
        self._log("WebSocket connected. Sending init/auth message.")
        self.ingestion_id = str(uuid.uuid4())
        init_message = InitMessage(
            event="init",
            protocolVersion=2,
            token=self.token,
            sdk={'name': SDK_NAME, 'version': _sdk_version()},
        )
        self._send_raw(init_message)

    def _on_message(self, ws: websocket.WebSocketApp, message: str) -> None:
        try:
            msg_data = json.loads(message)
            msg_type = msg_data.get("type")

            warning = msg_data.get("warning")
            if warning:
                self._log(f"Ingestion rejected part of a message: {warning}")

            if msg_type == "ack-authorized":
                self.authorized = True
                self._authorized_at = time.monotonic()
                self._log("Authorization acknowledged by server.")

                if self._on_authorized:
                    ack = InitAck(
                        type="ack-authorized",
                        customMetrics=msg_data.get("customMetrics", [])
                    )
                    self._on_authorized(ack)

                # Send context first if we have one
                if self._process_context:
                    self._send_context_start()

                for serialized in self.pending_observed.values():
                    self._send_serialized(serialized)
                for serialized in self.pending.values():
                    self._send_serialized(serialized)

            elif msg_type == "ack-observed":
                hash_val = msg_data.get("hash")
                if hash_val:
                    self.pending_observed.ack(hash_val)

            elif msg_type == "custom-metric-change":
                if self._on_custom_metric_change:
                    raw_specs = msg_data.get("customMetrics", [])
                    specs = [parse_custom_metric_spec(s) for s in raw_specs]
                    self._on_custom_metric_change(specs)

            elif 'seq' in msg_data:
                self.pending.ack(str(msg_data['seq']))

        except Exception as e:
            self._log(f"Error parsing message from server: {e}")

    def _on_close(self, ws: websocket.WebSocketApp, close_status_code: Optional[int], close_msg: Optional[str]) -> None:
        code = close_status_code or 0
        reason = close_msg or ""
        self._log(f"WebSocket disconnected. Code: {code}, Reason: {reason}")
        self.authorized = False
        if self._authorized_at is not None and time.monotonic() - self._authorized_at >= STABLE_CONNECTION_SECONDS:
            self._reconnect_attempt = 0
        self._authorized_at = None

        if self.should_reconnect:
            delay = reconnect_delay(self._reconnect_attempt, close_status_code)
            self._reconnect_attempt += 1
            self._log(f"Reconnecting in {delay:.1f} s.")
            self._reconnect_timer = threading.Timer(delay, self._connect)
            self._reconnect_timer.start()

    def _on_error(self, ws: websocket.WebSocketApp, error: Exception) -> None:
        self._log(f"WebSocket encountered an error: {error}")

    def _send_raw(self, message: Any) -> None:
        try:
            self._send_serialized(serialize_message(message))
        except Exception:
            pass

    def _send_serialized(self, serialized: str) -> None:
        if self.socket:
            try:
                self.socket.send(serialized)
            except Exception:
                pass

    def _send_context_start(self) -> None:
        if not self._process_context:
            return
        seq = self.next_seq()
        context_msg = StartProcessContextMessage(
            event='context-start',
            seq=seq,
            timestamp=self._process_context['timestamp'],
            ingestionId=self.ingestion_id,
            type='process',
            serviceEntityHash=self._process_context['serviceEntityHash'],
            resources=self._process_context['resources'],
        )
        self._send_raw(context_msg)

    def set_process_context(self, service_entity_hash: str, resources: Dict[str, AttributeType]) -> None:
        self._process_context = {
            'serviceEntityHash': service_entity_hash,
            'resources': resources,
            'timestamp': int(time.time() * 1_000_000_000),
        }
        if self.authorized:
            self._send_context_start()

    def send_message(self, message: Any) -> None:
        serialized = serialize_message(message)
        event = getattr(message, 'event', None)
        # 1, 10, 100, ...: enough to notice drops, without a line per message during an outage
        if event in ('new-entity', 'new-interaction'):
            dropped = self.pending_observed.add(message.hash, serialized)
            if dropped:
                self._dropped_observed += dropped
                if math.log10(self._dropped_observed).is_integer():
                    self._log(f"Dropped {self._dropped_observed} unacknowledged entity or interaction "
                              f"message(s) so far: more than {MAX_PENDING_OBSERVED} messages or "
                              f"{MAX_PENDING_OBSERVED_SIZE} characters were waiting.")
        elif getattr(message, 'seq', None) is not None:
            dropped = self.pending.add(str(message.seq), serialized)
            if dropped:
                self._dropped_messages += dropped
                if math.log10(self._dropped_messages).is_integer():
                    self._log(f"Dropped {self._dropped_messages} unacknowledged message(s) so far: "
                              f"more than {MAX_PENDING_MESSAGES} messages or {MAX_PENDING_SIZE} "
                              f"characters were waiting.")

        if self.authorized:
            self._send_serialized(serialized)

    def close(self) -> None:
        self.should_reconnect = False
        if self._reconnect_timer:
            self._reconnect_timer.cancel()
            self._reconnect_timer = None
        if self.socket:
            self.socket.close()
