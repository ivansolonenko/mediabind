// A 401 means the session ended (or there is none): the app asks to sign in again, but keeps
// whatever is in memory, so unsaved work survives. Calls that handle 401 themselves pass false.
let onUnauthorized = () => {};
export const setUnauthorizedHandler = (fn: () => void) => { onUnauthorized = fn; };

/** A request the server refused. */
export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly errors: string[]) {
    super(message);
  }
}
/** The text of anything thrown. */
export const messageOf = (e: unknown): string => (e instanceof Error ? e.message : String(e));

export async function api<T = unknown>(url: string, opts?: RequestInit, handle401 = true): Promise<T> {
  const res = await fetch(url, opts);
  let body: unknown = {};
  try { body = await res.json(); } catch { /* ignore */ }
  if (!res.ok) {
    const { error, errors } = body as { error?: string; errors?: string[] };
    if (res.status === 401 && handle401) onUnauthorized();
    throw new ApiError(error || `Request failed (${res.status})`, res.status, errors || []);
  }
  return body as T;
}
export const post = <T = unknown>(url: string, data: unknown, handle401 = true) => api<T>(url, {
  method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data),
}, handle401);
