#!/usr/bin/env python3
"""Writes the Grafana dashboard as a ConfigMap that Grafana loads by itself."""
import json
from pathlib import Path

DS = {"type": "prometheus", "uid": "prometheus"}
RQ = 'envoy_cluster_upstream_rq_xx{envoy_cluster_name=~"service/demo/demo-app-.*"%s}'
NAME = 'label_replace(%s, "track", "$1", "envoy_cluster_name", "service/demo/demo-app-([a-z]+)/.*")'
COLORS = [("stable", "#3274D9"), ("canary", "#FF9830"),
          ("Pass", "#56A64B"), ("Fail", "#E02F44"), ("NotEnoughData", "#8E8E8E"), ("MetricsUnavailable", "#A352CC")]


def by_track(expr):
    return NAME % expr


def panel(kind, title, grid, targets, unit="short", **options):
    x, y, w, h = grid
    defaults = {"unit": unit, "min": 0, **options.pop("defaults", {})}
    overrides = [
        {"matcher": {"id": "byName", "options": n}, "properties": [{"id": "color", "value": {"mode": "fixed", "fixedColor": c}}]}
        for n, c in COLORS
    ]
    return {
        "type": kind, "title": title, "datasource": DS, "gridPos": {"x": x, "y": y, "w": w, "h": h},
        "targets": [{"refId": chr(65 + i), "datasource": DS, "expr": e, "legendFormat": l, **extra} for i, (e, l, extra) in enumerate(targets)],
        "fieldConfig": {"defaults": defaults, "overrides": overrides + options.pop("overrides", [])}, **options,
    }


rate = f"sum by (envoy_cluster_name) (rate({RQ % ''}[30s]))"
errors = f"""sum by (envoy_cluster_name) (rate({RQ % ',envoy_response_code_class="5"'}[30s]))"""
p95 = 'histogram_quantile(0.95, sum by (envoy_cluster_name, le) (rate(envoy_cluster_upstream_rq_time_bucket{envoy_cluster_name=~"service/demo/demo-app-.*"}[30s])))'

panels = [
    panel("stat", "Traffic to the new version", (0, 0, 6, 5), [('max(safeship_canary_weight_percent{app="demo-app"}) or vector(0)', "", {})], "percent"),
    panel("stat", "Current step (0 = no active release)", (6, 0, 6, 5), [('max(safeship_current_step{app="demo-app"}) or vector(0)', "", {})]),
    panel("stat", "Finished releases since the controller started", (12, 0, 12, 5), [("sum by (outcome) (safeship_releases_finished_total)", "{{outcome}}", {})]),
    panel("timeseries", "Traffic share", (0, 5, 12, 8), [(by_track(f"100 * {rate} / scalar(sum({rate}))"), "{{track}}", {})], "percent"),
    panel("timeseries", "Error rate", (12, 5, 12, 8), [(by_track(f"100 * ({errors} or 0 * {rate}) / {rate}"), "{{track}}", {})], "percent"),
    panel("timeseries", "95th percentile response time", (0, 13, 12, 8), [(by_track(p95), "{{track}}", {})], "ms"),
    panel("timeseries", "Health checks per minute", (12, 13, 12, 8), [("sum by (result) (increase(safeship_decisions_total[1m]))", "{{result}}", {})]),
    panel("table", "Release history", (0, 21, 24, 9),
          [("1000 * safeship_release_started_timestamp_seconds", "", {"instant": True, "format": "table"})],
          "string", defaults={"min": None},
          overrides=[{"matcher": {"id": "byName", "options": "Started"}, "properties": [{"id": "unit", "value": "dateTimeAsIso"}]}],
          transformations=[{"id": "organize", "options": {
              "excludeByName": {n: True for n in ("Time", "__name__", "container", "endpoint", "instance", "job", "namespace", "pod")},
              "indexByName": {"Value": 0, "release": 1, "app": 2, "phase": 3, "reason": 4},
              "renameByName": {"Value": "Started", "release": "Release", "app": "App", "phase": "Outcome", "reason": "Reason"}}}],
          options={"sortBy": [{"displayName": "Started", "desc": True}]}),
]
dashboard = {"uid": "safeship", "title": "SafeShip", "refresh": "5s", "time": {"from": "now-15m", "to": "now"},
             "schemaVersion": 41, "panels": [{"id": i + 1, **p} for i, p in enumerate(panels)]}
manifest = {"apiVersion": "v1", "kind": "ConfigMap",
            "metadata": {"name": "safeship-dashboard", "namespace": "monitoring", "labels": {"grafana_dashboard": "1"}},
            "data": {"safeship.json": json.dumps(dashboard, indent=1)}}
out = Path(__file__).parent.parent / "deploy" / "monitoring" / "dashboard.json"
out.write_text(json.dumps(manifest, indent=1) + "\n", encoding="utf-8", newline="\n")
