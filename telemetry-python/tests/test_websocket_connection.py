"""Tests for WebSocketConnection V2."""

import json
from unittest.mock import Mock, patch

from comprehend_telemetry.websocket_connection import (
    MAX_PENDING_MESSAGES,
    MAX_PENDING_OBSERVED,
    PendingMessages,
    WebSocketConnection,
    reconnect_delay,
)
from comprehend_telemetry.wire_protocol import (
    serialize_message,
    NewObservedServiceMessage,
    NewObservedHttpRouteMessage,
    ObservationMessage,
    HttpServerObservation,
    TimeSeriesMetricsMessage,
    TimeSeriesDataPoint,
    CumulativeMetricsMessage,
    CumulativeDataPoint,
    TraceSpansMessage,
    TraceSpan,
    DatabaseQueryMessage,
)


class TestPendingMessages:
    def test_keeps_messages_oldest_first_and_forgets_acked_ones(self):
        pending = PendingMessages(10, 1000)
        pending.add('hash:a', 'a')
        pending.add('seq:1', 's1')
        pending.add('seq:2', 's2')
        pending.ack('seq:1')
        pending.ack('seq:999')  # unknown: no error
        assert pending.values() == ['a', 's2']

    def test_drops_the_oldest_beyond_the_count_limit(self):
        pending = PendingMessages(2, 1000)
        assert pending.add('seq:1', 'one') == 0
        assert pending.add('seq:2', 'two') == 0
        assert pending.add('seq:3', 'three') == 1
        assert pending.values() == ['two', 'three']

    def test_drops_the_oldest_beyond_the_size_limit(self):
        pending = PendingMessages(100, 10)
        pending.add('seq:1', '12345')
        pending.add('seq:2', '12345')
        assert pending.add('seq:3', '123') == 1
        assert pending.values() == ['12345', '123']
        # A message bigger than the whole limit is not kept at all.
        assert pending.add('seq:4', '12345678901') == 3
        assert len(pending) == 0


class TestReconnectDelay:
    def test_doubles_up_to_a_minute_half_of_it_random(self):
        assert reconnect_delay(0, 1006, lambda: 0) == 0.5
        assert reconnect_delay(0, 1006, lambda: 1) == 1.0
        assert reconnect_delay(3, 1011, lambda: 1) == 8.0
        assert reconnect_delay(10, None, lambda: 1) == 60.0
        assert reconnect_delay(1000, 1006, lambda: 1) == 60.0

    def test_waits_minutes_when_the_key_or_init_is_refused(self):
        assert reconnect_delay(0, 1008, lambda: 1) == 60.0
        assert reconnect_delay(1, 1002, lambda: 1) == 120.0
        assert reconnect_delay(3, 1008, lambda: 1) == 480.0
        assert reconnect_delay(10, 1008, lambda: 1) == 600.0


class TestWebSocketConnection:
    def setup_method(self):
        self.log_messages = []
        self.mock_logger = Mock(side_effect=lambda msg: self.log_messages.append(msg))
        self.mock_socket = Mock()
        self.mock_socket_class = Mock(return_value=self.mock_socket)
        self.mock_thread = Mock()
        self.mock_thread_class = Mock(return_value=self.mock_thread)
        self.mock_timer = Mock()
        self.mock_timer_class = Mock(return_value=self.mock_timer)

    def _create_connection(self, **kwargs):
        with patch('comprehend_telemetry.websocket_connection.websocket.WebSocketApp', self.mock_socket_class), \
             patch('comprehend_telemetry.websocket_connection.threading.Thread', self.mock_thread_class):
            return WebSocketConnection('test-org', 'test-token', self.mock_logger, **kwargs)

    def test_connection_url(self):
        conn = self._create_connection()
        call_args = self.mock_socket_class.call_args
        assert call_args[0][0] == 'wss://ingestion.comprehend.dev/test-org/observations'
        conn.close()

    def test_on_open_sends_v2_init(self):
        conn = self._create_connection()
        on_open = self.mock_socket_class.call_args[1]['on_open']
        on_open(self.mock_socket)

        sent_data = self.mock_socket.send.call_args[0][0]
        sent_message = json.loads(sent_data)
        assert sent_message['event'] == 'init'
        assert sent_message['protocolVersion'] == 2
        assert sent_message['token'] == 'test-token'
        from importlib.metadata import version
        assert sent_message['sdk'] == {'name': 'comprehend-telemetry', 'version': version('comprehend-telemetry')}
        conn.close()

    def test_authorization_with_custom_metrics(self):
        authorized_acks = []
        conn = self._create_connection(
            on_authorized=lambda ack: authorized_acks.append(ack)
        )

        on_message = self.mock_socket_class.call_args[1]['on_message']
        auth_ack = json.dumps({
            'type': 'ack-authorized',
            'customMetrics': [{'type': 'cumulative', 'id': 'test', 'attributes': [], 'subject': 'h1'}]
        })
        on_message(self.mock_socket, auth_ack)

        assert conn.authorized is True
        assert len(authorized_acks) == 1
        assert len(authorized_acks[0].customMetrics) == 1
        conn.close()

    def test_next_seq_increments(self):
        conn = self._create_connection()
        assert conn.next_seq() == 1
        assert conn.next_seq() == 2
        assert conn.next_seq() == 3
        conn.close()

    def test_message_queuing_for_every_kind_in_order(self):
        conn = self._create_connection()
        entity = NewObservedServiceMessage(hash='h1', name='svc')
        messages = [
            ObservationMessage(seq=1, observations=[]),
            TimeSeriesMetricsMessage(seq=2, data=[]),
            CumulativeMetricsMessage(seq=3, data=[]),
            TraceSpansMessage(seq=4, data=[]),
            DatabaseQueryMessage(seq=5, query="SELECT 1", from_="a", to="b", timestamp=0, duration=0),
        ]
        conn.send_message(messages[0])
        conn.send_message(entity)
        for message in messages[1:]:
            conn.send_message(message)
        assert conn.pending_observed.values() == [serialize_message(entity)]
        assert conn.pending.values() == [serialize_message(m) for m in messages]
        conn.close()

    def test_replays_entities_first_and_telemetry_does_not_push_them_out(self):
        conn = self._create_connection()
        conn.send_message(CumulativeMetricsMessage(seq=1, data=[]))
        conn.send_message(NewObservedServiceMessage(hash='svc', name='svc'))
        for seq in range(2, MAX_PENDING_MESSAGES * 2 + 1):
            conn.send_message(CumulativeMetricsMessage(seq=seq, data=[]))

        self.mock_socket.send.reset_mock()
        on_message = self.mock_socket_class.call_args[1]['on_message']
        on_message(self.mock_socket, json.dumps({'type': 'ack-authorized', 'customMetrics': []}))
        replayed = [json.loads(c[0][0]) for c in self.mock_socket.send.call_args_list]
        assert replayed[0]['hash'] == 'svc'
        assert len(replayed) == 1 + MAX_PENDING_MESSAGES
        conn.close()

    def test_keeps_at_most_max_pending_observed_dropping_the_oldest(self):
        conn = self._create_connection()
        for i in range(1, MAX_PENDING_OBSERVED + 4):
            conn.send_message(NewObservedServiceMessage(hash=f'svc{i}', name='svc'))
        assert any(m.startswith('Dropped 1 unacknowledged entity or interaction message(s)')
                   for m in self.log_messages)
        hashes = [json.loads(s)['hash'] for s in conn.pending_observed.values()]
        assert len(hashes) == MAX_PENDING_OBSERVED
        assert hashes[0] == 'svc4'
        conn.close()

    def test_keeps_at_most_max_pending_messages_dropping_the_oldest(self):
        conn = self._create_connection()
        for seq in range(1, MAX_PENDING_MESSAGES + 4):
            conn.send_message(CumulativeMetricsMessage(seq=seq, data=[]))
        assert any(m.startswith('Dropped 1 unacknowledged message(s)') for m in self.log_messages)

        self.mock_socket.send.reset_mock()
        on_message = self.mock_socket_class.call_args[1]['on_message']
        on_message(self.mock_socket, json.dumps({'type': 'ack-authorized', 'customMetrics': []}))
        seqs = [json.loads(c[0][0])['seq'] for c in self.mock_socket.send.call_args_list]
        assert len(seqs) == MAX_PENDING_MESSAGES
        assert seqs[0] == 4
        conn.close()

    def test_logs_the_warning_of_an_ack_and_drops_the_message(self):
        conn = self._create_connection()
        on_message = self.mock_socket_class.call_args[1]['on_message']
        conn.send_message(CumulativeMetricsMessage(seq=7, data=[]))
        on_message(self.mock_socket, json.dumps({
            'type': 'ack-cumulative', 'seq': 7, 'warning': 'Rejected the message: data[0] is not a number'}))
        assert 'Ingestion rejected part of a message: Rejected the message: data[0] is not a number' \
            in self.log_messages
        assert len(conn.pending) == 0
        conn.close()

    def test_seq_based_ack_dispatch(self):
        conn = self._create_connection()
        on_message = self.mock_socket_class.call_args[1]['on_message']

        # Auth first
        on_message(self.mock_socket, json.dumps({'type': 'ack-authorized', 'customMetrics': []}))

        # Add messages
        obs = ObservationMessage(seq=1, observations=[])
        conn.send_message(obs)
        ts = TimeSeriesMetricsMessage(seq=2, data=[])
        conn.send_message(ts)

        # Ack observations
        on_message(self.mock_socket, json.dumps({'type': 'ack-observations', 'seq': 1}))
        assert conn.pending.values() == [serialize_message(ts)]

        # Ack timeseries
        on_message(self.mock_socket, json.dumps({'type': 'ack-timeseries', 'seq': 2}))
        assert conn.pending.values() == []

        conn.close()

    def test_entity_ack(self):
        conn = self._create_connection()
        on_message = self.mock_socket_class.call_args[1]['on_message']

        entity = NewObservedServiceMessage(hash='h1', name='svc')
        conn.send_message(entity)
        assert len(conn.pending_observed) == 1

        on_message(self.mock_socket, json.dumps({'type': 'ack-observed', 'hash': 'h1'}))
        assert len(conn.pending_observed) == 0
        conn.close()

    def test_custom_metric_change_callback(self):
        changes = []
        conn = self._create_connection(
            on_custom_metric_change=lambda specs: changes.append(specs)
        )
        on_message = self.mock_socket_class.call_args[1]['on_message']

        on_message(self.mock_socket, json.dumps({
            'type': 'custom-metric-change',
            'customMetrics': [{'type': 'timeseries', 'id': 'new.metric', 'attributes': [], 'subject': 'h'}]
        }))

        assert len(changes) == 1
        assert len(changes[0]) == 1
        conn.close()

    def test_replay_on_reconnect(self):
        conn = self._create_connection()

        # Queue messages before auth
        entity = NewObservedServiceMessage(hash='h1', name='svc')
        conn.send_message(entity)
        obs = ObservationMessage(seq=1, observations=[])
        conn.send_message(obs)

        self.mock_socket.send.reset_mock()

        # Authorize
        on_message = self.mock_socket_class.call_args[1]['on_message']
        on_message(self.mock_socket, json.dumps({'type': 'ack-authorized', 'customMetrics': []}))

        # Should replay both
        assert self.mock_socket.send.call_count == 2
        conn.close()

    def test_process_context_sent_on_auth(self):
        conn = self._create_connection()

        # Set process context before auth
        conn.set_process_context('hash1', {'service.name': 'test'})

        self.mock_socket.send.reset_mock()

        # Authorize
        on_message = self.mock_socket_class.call_args[1]['on_message']
        on_message(self.mock_socket, json.dumps({'type': 'ack-authorized', 'customMetrics': []}))

        # Context should be sent first
        calls = self.mock_socket.send.call_args_list
        assert len(calls) >= 1
        first_msg = json.loads(calls[0][0][0])
        assert first_msg['event'] == 'context-start'
        assert first_msg['type'] == 'process'
        assert first_msg['serviceEntityHash'] == 'hash1'
        conn.close()

    def test_process_context_sent_immediately_if_authorized(self):
        conn = self._create_connection()

        # Authorize first
        on_message = self.mock_socket_class.call_args[1]['on_message']
        on_message(self.mock_socket, json.dumps({'type': 'ack-authorized', 'customMetrics': []}))
        self.mock_socket.send.reset_mock()

        # Set process context after auth
        conn.set_process_context('hash1', {'service.name': 'test'})

        # Should send immediately
        assert self.mock_socket.send.call_count == 1
        sent = json.loads(self.mock_socket.send.call_args[0][0])
        assert sent['event'] == 'context-start'
        conn.close()

    def test_reconnection_on_close(self):
        with patch('comprehend_telemetry.websocket_connection.websocket.WebSocketApp', self.mock_socket_class), \
             patch('comprehend_telemetry.websocket_connection.threading.Thread', self.mock_thread_class), \
             patch('comprehend_telemetry.websocket_connection.threading.Timer', self.mock_timer_class):

            conn = WebSocketConnection('test-org', 'test-token', self.mock_logger)

            on_close = self.mock_socket_class.call_args[1]['on_close']
            on_close(self.mock_socket, 1000, 'Normal closure')

            assert conn.authorized is False
            self.mock_timer_class.assert_called_once()
            self.mock_timer.start.assert_called_once()
            conn.close()

    def test_backs_off_and_starts_over_after_a_stable_connection(self):
        with patch('comprehend_telemetry.websocket_connection.websocket.WebSocketApp', self.mock_socket_class), \
             patch('comprehend_telemetry.websocket_connection.threading.Thread', self.mock_thread_class), \
             patch('comprehend_telemetry.websocket_connection.threading.Timer', self.mock_timer_class), \
             patch('comprehend_telemetry.websocket_connection.random.random', return_value=1.0), \
             patch('comprehend_telemetry.websocket_connection.time.monotonic') as monotonic:
            monotonic.return_value = 1000.0
            conn = WebSocketConnection('test-org', 'test-token', self.mock_logger)
            on_close = self.mock_socket_class.call_args[1]['on_close']
            on_message = self.mock_socket_class.call_args[1]['on_message']

            for _ in range(3):
                on_close(self.mock_socket, 1006, '')
            on_close(self.mock_socket, 1008, 'Authorization failed')
            delays = [c[0][0] for c in self.mock_timer_class.call_args_list]
            assert delays == [1.0, 2.0, 4.0, 480.0]

            # Authorized for longer than a blip: the next close is a first attempt again.
            on_message(self.mock_socket, json.dumps({'type': 'ack-authorized', 'customMetrics': []}))
            monotonic.return_value = 1031.0
            on_close(self.mock_socket, 1006, '')
            assert self.mock_timer_class.call_args[0][0] == 1.0
            conn.close()

    def test_no_reconnect_after_explicit_close(self):
        with patch('comprehend_telemetry.websocket_connection.websocket.WebSocketApp', self.mock_socket_class), \
             patch('comprehend_telemetry.websocket_connection.threading.Thread', self.mock_thread_class), \
             patch('comprehend_telemetry.websocket_connection.threading.Timer', self.mock_timer_class):

            conn = WebSocketConnection('test-org', 'test-token', self.mock_logger)
            conn.close()

            on_close = self.mock_socket_class.call_args[1]['on_close']
            on_close(self.mock_socket, 1000, 'Explicit close')

            self.mock_timer_class.assert_not_called()

    def test_malformed_message_handling(self):
        conn = self._create_connection()
        on_message = self.mock_socket_class.call_args[1]['on_message']
        on_message(self.mock_socket, '{invalid json}')

        error_logged = any('Error parsing message' in msg for msg in self.log_messages)
        assert error_logged
        conn.close()

    def test_send_when_socket_errors(self):
        conn = self._create_connection()
        conn.authorized = True
        self.mock_socket.send.side_effect = Exception('Connection closed')

        entity = NewObservedServiceMessage(hash='h1', name='svc')
        conn.send_message(entity)  # should not raise
        conn.close()
