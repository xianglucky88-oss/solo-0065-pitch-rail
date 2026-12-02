import { get } from './http.js';

const postJSON = (path, body) =>
  get(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });

export const buildHandover = request => postJSON('/api/handover/build', request);
export const buildRecovery = request => postJSON('/api/handover/recovery', request);
export const reviewHandover = handover => postJSON('/api/handover/review', handover);
export const fetchScenario = () => get('/api/handover/scenario');

// apply 需要区分 409 批次不符与其他错误，单独封装以便 UI 保留原状态。
export async function applyRecovery(handover, recovery) {
  const response = await fetch('/api/handover/apply', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ handover, recovery }),
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) {
    const error = new Error(data.error || `HTTP ${response.status}`);
    error.code = data.code || `http-${response.status}`;
    error.status = response.status;
    throw error;
  }
  return data; // { handover, review, report }
}
