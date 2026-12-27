"""SafeShip demo service: a small API with faults that can be switched on.

Faults come from environment variables, so a "bad release" is an image built
with different defaults. FAULT_API=true also allows changes while running.
"""

import asyncio
import json
import os
import random
import sys
import time
from collections import deque
from dataclasses import asdict, dataclass, fields

from fastapi import FastAPI, HTTPException, Request, Response
from opentelemetry import trace
from opentelemetry.trace import SpanKind, StatusCode
from prometheus_client import CONTENT_TYPE_LATEST, Counter, Histogram, generate_latest

VERSION = os.getenv("APP_VERSION", "dev")

REQUESTS = Counter("demo_requests_total", "Requests served", ["version", "status"])
LATENCY = Histogram(
    "demo_request_duration_seconds",
    "Request duration",
    ["version"],
    buckets=(0.005, 0.01, 0.025, 0.05, 0.1, 0.2, 0.3, 0.5, 0.75, 1, 2, 5),
)


@dataclass
class Faults:
    error_rate: float = 0.0  # share of requests that fail, 0 to 1
    latency_ms: float = 0.0  # extra delay for every request
    leak_mb_per_second: float = 0.0  # memory kept forever
    overload_rps: float = 0.0  # above this rate per pod, half the requests fail; 0 = off
    crash_on_start: bool = False

    @classmethod
    def from_env(cls) -> "Faults":
        values = {}
        for field in fields(cls):
            raw = os.getenv(f"FAULT_{field.name.upper()}")
            if raw:
                values[field.name] = raw.lower() == "true" if field.type is bool else float(raw)
        return cls(**values)


class RateMeter:
    """Requests per second, averaged over a short sliding window."""

    def __init__(self, window: float = 5.0):
        self.window = window
        self.times: deque[float] = deque()

    def hit(self, now: float) -> float:
        self.times.append(now)
        while self.times[0] <= now - self.window:
            self.times.popleft()
        return len(self.times) / self.window


faults = Faults.from_env()
meter = RateMeter()
leaked: list[bytearray] = []

if faults.crash_on_start:
    sys.exit("fault: crash on start")


def start_tracing() -> None:
    """Sends traces if an address is configured. Otherwise tracing costs nothing."""
    if os.getenv("OTEL_EXPORTER_OTLP_ENDPOINT"):
        from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
        from opentelemetry.sdk.trace import TracerProvider
        from opentelemetry.sdk.trace.export import BatchSpanProcessor

        provider = TracerProvider()
        provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter()))
        trace.set_tracer_provider(provider)


start_tracing()
tracer = trace.get_tracer("demo-app")


async def leak_forever() -> None:
    while True:
        await asyncio.sleep(1)
        size = int(faults.leak_mb_per_second * 1024 * 1024)
        if size:
            leaked.append(bytearray(os.urandom(4096)) * (size // 4096))


async def lifespan(_: FastAPI):
    task = asyncio.create_task(leak_forever())
    yield
    task.cancel()


app = FastAPI(title="SafeShip demo", lifespan=lifespan)


def should_fail() -> bool:
    overloaded = 0 < faults.overload_rps < meter.hit(time.monotonic())
    return random.random() < max(faults.error_rate, 0.5 if overloaded else 0.0)


@app.get("/")
async def work(response: Response) -> dict:
    """The endpoint that users call."""
    start = time.perf_counter()
    failed = should_fail()
    with tracer.start_as_current_span("GET /", kind=SpanKind.SERVER) as span:
        # Real services vary, so each request takes roughly 5 to 25 ms.
        await asyncio.sleep(random.uniform(0.005, 0.025) + faults.latency_ms / 1000)
        if failed:
            span.set_status(StatusCode.ERROR)
            trace_id = f"{span.get_span_context().trace_id:032x}"
            print(json.dumps({"level": "error", "message": "request failed", "version": VERSION, "trace_id": trace_id}), flush=True)
    response.status_code = 500 if failed else 200
    response.headers["X-App-Version"] = VERSION
    REQUESTS.labels(VERSION, response.status_code).inc()
    LATENCY.labels(VERSION).observe(time.perf_counter() - start)
    return {"version": VERSION, "ok": not failed}


@app.get("/healthz")
async def healthz() -> dict:
    return {"status": "ok", "version": VERSION}


@app.get("/metrics")
async def metrics() -> Response:
    return Response(generate_latest(), media_type=CONTENT_TYPE_LATEST)


@app.put("/faults")
async def set_faults(request: Request) -> dict:
    """Change faults while running. Off unless FAULT_API=true."""
    if os.getenv("FAULT_API") != "true":
        raise HTTPException(status_code=404)
    changes = await request.json()
    known = {field.name for field in fields(Faults)} - {"crash_on_start"}
    if not isinstance(changes, dict) or not changes.keys() <= known:
        raise HTTPException(status_code=422, detail=f"allowed fields: {sorted(known)}")
    for name, value in changes.items():
        if isinstance(value, bool) or not isinstance(value, (int, float)) or value < 0:
            raise HTTPException(status_code=422, detail=f"{name} must be a number of 0 or more")
    for name, value in changes.items():
        setattr(faults, name, float(value))
    return asdict(faults)
