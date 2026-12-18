// The desktop app (cmd/world-editor-app) shows the editor in a webview,
// which closes without running beforeunload. So the app asks the page
// instead: GET /app/ask waits until the user tries to close, then the page
// runs its own beforeunload check (App's: unsaved edits, edits still on
// their way, typing not yet committed from a field) and posts the answer.
// The plain `world-editor` server has no /app/ask, so in a browser this
// stops after one 404.

const headers = { "X-Bellweather-Editor": "1" };

/** Whether the page's own beforeunload handlers want to keep it open. */
export function hasUnsavedWork(): boolean {
  const e = new Event("beforeunload", { cancelable: true });
  window.dispatchEvent(e);
  return e.defaultPrevented;
}

export async function answerCloseChecks(): Promise<void> {
  for (;;) {
    let res: Response;
    try {
      res = await fetch("/app/ask", { headers });
    } catch {
      await new Promise((r) => setTimeout(r, 1000));
      continue;
    }
    if (res.status === 404) return;
    if (res.status === 204) continue; // nothing asked yet: wait again
    if (res.status !== 200) {
      await new Promise((r) => setTimeout(r, 1000));
      continue;
    }
    await fetch("/app/unsaved", {
      method: "POST",
      headers,
      body: hasUnsavedWork() ? "yes" : "no",
    }).catch(() => {});
  }
}
