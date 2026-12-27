import json
import os
import subprocess
import sys
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

import app as demo


@pytest.fixture
def client(monkeypatch):
    monkeypatch.setattr(demo, "faults", demo.Faults())
    monkeypatch.setattr(demo, "meter", demo.RateMeter())
    with TestClient(demo.app) as c:
        yield c


def test_healthy_by_default(client):
    assert all(client.get("/").status_code == 200 for _ in range(30))
    assert client.get("/healthz").json()["status"] == "ok"


def test_error_fault(client):
    demo.faults.error_rate = 1.0
    assert client.get("/").status_code == 500
    assert client.get("/healthz").status_code == 200


def test_latency_fault(client):
    demo.faults.latency_ms = 150
    assert client.get("/").elapsed.total_seconds() >= 0.15


def test_overload_fault_needs_load(client, monkeypatch):
    demo.faults.overload_rps = 10
    monkeypatch.setattr(demo.random, "random", lambda: 0.4)
    assert client.get("/").status_code == 200
    for _ in range(60):
        demo.meter.hit(demo.time.monotonic())
    assert client.get("/").status_code == 500


def test_rate_meter_forgets_old_requests():
    meter = demo.RateMeter(window=5)
    for _ in range(50):
        meter.hit(100.0)
    assert meter.hit(100.0) == pytest.approx(10.2)
    assert meter.hit(106.0) == pytest.approx(0.2)


def test_metrics_include_version_and_status(client):
    client.get("/")
    assert f'demo_requests_total{{status="200",version="{demo.VERSION}"}}' in client.get("/metrics").text


def test_fault_api_is_off_by_default(client):
    assert client.put("/faults", json={"error_rate": 1}).status_code == 404


def test_fault_api(client, monkeypatch):
    monkeypatch.setenv("FAULT_API", "true")
    assert client.put("/faults", json={"error_rate": 0.5}).json()["error_rate"] == 0.5
    for bad in ({"nope": 1}, {"error_rate": "x"}, {"error_rate": -1}, {"crash_on_start": True}, [1]):
        assert client.put("/faults", json=bad).status_code == 422


def test_faults_from_env(monkeypatch):
    monkeypatch.setenv("FAULT_ERROR_RATE", "0.1")
    monkeypatch.setenv("FAULT_CRASH_ON_START", "true")
    assert demo.Faults.from_env() == demo.Faults(error_rate=0.1, crash_on_start=True)


def test_crash_on_start_exits():
    result = subprocess.run(
        [sys.executable, "-c", "import app"],
        cwd=Path(demo.__file__).parent,
        env={**os.environ, "FAULT_CRASH_ON_START": "true"},
        capture_output=True,
        text=True,
    )
    assert result.returncode == 1
    assert "crash on start" in result.stderr


def test_failures_are_logged(client, capsys):
    demo.faults.error_rate = 1.0
    client.get("/")
    line = json.loads(capsys.readouterr().out.splitlines()[-1])
    assert line["level"] == "error" and len(line["trace_id"]) == 32


def test_failed_requests_are_traced(client, monkeypatch):
    from opentelemetry.sdk.trace import TracerProvider
    from opentelemetry.sdk.trace.export import SimpleSpanProcessor
    from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

    spans = InMemorySpanExporter()
    provider = TracerProvider()
    provider.add_span_processor(SimpleSpanProcessor(spans))
    monkeypatch.setattr(demo, "tracer", provider.get_tracer("test"))
    client.get("/")
    demo.faults.error_rate = 1.0
    client.get("/")
    assert [s.status.is_ok for s in spans.get_finished_spans()] == [True, False]
