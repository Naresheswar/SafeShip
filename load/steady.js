// Steady traffic at a fixed rate, whatever the app does.
// RATE = requests per second, DURATION = how long, URL = target.
// The "served" metric records which version answered each request.
import http from 'k6/http';
import { Trend } from 'k6/metrics';

const served = new Trend('served', true);

// HOST selects one of several apps behind the same gateway.
const headers = __ENV.HOST ? { Host: __ENV.HOST } : {};

export const options = {
  discardResponseBodies: true,
  scenarios: {
    steady: {
      executor: 'constant-arrival-rate',
      rate: Number(__ENV.RATE || 50),
      timeUnit: '1s',
      duration: __ENV.DURATION || '5m',
      preAllocatedVUs: 50,
      maxVUs: 300,
    },
  },
  summaryTrendStats: ['med', 'p(95)', 'max'],
};

export default function () {
  const res = http.get(__ENV.URL || 'http://localhost:8080/', { timeout: '5s', headers });
  served.add(res.timings.duration, { version: res.headers['X-App-Version'] || 'none', code: String(res.status) });
}
