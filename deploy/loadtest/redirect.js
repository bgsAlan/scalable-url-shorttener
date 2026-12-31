import http from 'k6/http';
import { check, sleep } from 'k6';

// Run with: k6 run -e BASE_URL=http://localhost:8080 -e SHORT_CODE=demo-docs deploy/loadtest/redirect.js
export const options = {
  stages: [
    { duration: '15s', target: 20 },
    { duration: '30s', target: 100 },
    { duration: '15s', target: 0 },
  ],
  thresholds: {
    http_req_duration: ['p(95)<150', 'p(99)<350'],
    http_req_failed: ['rate<0.01'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const SHORT_CODE = __ENV.SHORT_CODE || 'demo-docs';

export default function () {
  const health = http.get(`${BASE_URL}/api/health`);
  check(health, { 'health status 200': (r) => r.status === 200 });

  const redir = http.get(`${BASE_URL}/s/${SHORT_CODE}`, { redirects: 0 });
  check(redir, {
    'redirect returns 3xx or 404': (r) => (r.status >= 300 && r.status < 400) || r.status === 404,
  });

  sleep(0.1);
}
