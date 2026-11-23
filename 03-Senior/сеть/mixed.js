import http from 'k6/http';
import exec from 'k6/execution';
import { Counter } from 'k6/metrics';

const good = new Counter('completed_good');
const bad = new Counter('bad_result');
const writes = new Counter('accepted_operations');
const investor = __ENV.LINE === 'investor';
const base = __ENV.BASE || 'http://catalog:8080';
export const options = {
  scenarios: Object.fromEntries([5, 20, 50].map((rate, i) => ['step' + i, {
    executor: 'constant-arrival-rate', rate, timeUnit: '1s', duration: '30s',
    startTime: (30 * i) + 's', preAllocatedVUs: 8, maxVUs: 60
  }])),
  summaryTrendStats: ['avg', 'p(50)', 'p(95)', 'p(99)'],
  thresholds: {bad_result: ['count==0'], dropped_iterations: ['count==0'],
    ...Object.fromEntries([0, 1, 2].flatMap(i => [
      [`http_req_duration{scenario:step${i}}`, ['p(99)<200']],
      [`http_req_duration{scenario:step${i},method:POST}`, ['p(99)<200']]
    ]))}
};
export default function () {
  const i = exec.scenario.iterationInTest;
  const key = exec.scenario.name + '-' + i;
  const write = i % 10 === 0;
  let r;
  if (write) {
    const url = investor ? '/portfolios/P1/imports' : '/orders';
    const body = investor ? 'op_id,cash_kopecks\n' + key + ',1\n' : '{"sku":"A","quantity":1}';
    r = http.post(base + url, body, {headers: {'Authorization':'Bearer demo', 'Idempotency-Key':key,
      'Content-Type': investor ? 'text/csv' : 'application/json'}});
  } else {
    r = http.get(base + (investor ? '/positions/P1' : '/products/A'));
  }
  let ok = false;
  if (r.status === (write && !investor ? 201 : 200)) {
    try {
      const body = r.json();
      if (write) {
        const id = investor ? body.job_id : body.order_id;
        ok = Number.isSafeInteger(id) && id > 0;
      } else {
        ok = investor ? body.account === 'P1' : body.sku === 'A';
      }
    } catch (err) {
      // Повреждённое тело при успешном HTTP-статусе тоже расходует бюджет ошибок.
      ok = false;
    }
  }
  writes.add(write && ok ? 1 : 0);
  good.add(ok ? 1 : 0);
  bad.add(ok ? 0 : 1);
}
