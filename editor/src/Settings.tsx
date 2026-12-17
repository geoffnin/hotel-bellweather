import { useCallback, useEffect, useState } from "react";
import { api, type Settings } from "./api";
import { Icon } from "./icons";

/** The window event the Settings dialog sends when it closes. */
export const settingsChanged = "bellweather:settings";

/** Where each provider hands out API keys. */
const keyPages: Record<string, string> = {
  gemini: "https://aistudio.google.com/apikey",
  groq: "https://console.groq.com/keys",
  openrouter: "https://openrouter.ai/settings/keys",
  anthropic: "https://platform.claude.com/settings/keys",
};

/** The editor's Settings dialog, opened from the gear in the top bar. It
 * holds editor settings only; world data stays in the workspaces. For now
 * that is the AI providers' keys, which the playtest bots use. Keys go one
 * way: the editor saves them and only ever reports whether each is set. */
export function SettingsDialog({ onClose: close, onError }: { onClose: () => void; onError: (text: string) => void }) {
  // Views that show keys (Playtest › Bots) refresh when the dialog closes.
  const onClose = useCallback(() => {
    window.dispatchEvent(new Event(settingsChanged));
    close();
  }, [close]);
  const [settings, setSettings] = useState<Settings>();
  const load = useCallback(() => api.settings().then(setSettings), []);
  useEffect(() => {
    load().catch((e) => onError(e.message));
  }, [load, onError]);

  // While the user approves a Connect in the browser, watch for the key.
  const connecting = !!settings?.providers.some((p) => p.connecting);
  useEffect(() => {
    if (!connecting) return;
    const t = setInterval(() => load().catch(() => {}), 2000);
    return () => clearInterval(t);
  }, [connecting, load]);

  const [approveURL, setApproveURL] = useState("");
  const connect = async (provider: string) => {
    try {
      const res = await api.settingsConnect(provider);
      if (!res.opened) window.open(res.url, "_blank", "noopener");
      setApproveURL(res.url);
      await load();
    } catch (e) {
      onError((e as Error).message);
    }
  };
  // The provider whose key field is open, and what's typed in it.
  const [editing, setEditing] = useState("");
  const [draft, setDraft] = useState("");
  const saveKey = async (provider: string, key: string) => {
    try {
      setSettings(await api.settingsKey(provider, key));
      setEditing("");
      setDraft("");
    } catch (e) {
      onError((e as Error).message);
    }
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      if (editing) setEditing("");
      else onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [editing, onClose]);

  return (
    <div className="modal-bg" onMouseDown={onClose}>
      <div className="modal settings" onMouseDown={(e) => e.stopPropagation()} role="dialog" aria-modal="true" aria-label="Settings">
        <h2>Settings</h2>
        <div className="body">
          <h3>AI providers</h3>
          <p className="muted small">Keys for the LLM players in Playtest › Bots. Runs skip models whose provider has no key.</p>
          {!settings ? (
            <p className="muted">Loading…</p>
          ) : settings.problem ? (
            <p className="muted">{settings.problem}</p>
          ) : (
            <>
              <ul className="providers">
                {settings.providers.map((p) => (
                  <li key={p.name} className={p.hasKey ? "ok" : ""}>
                    <Icon name={p.hasKey ? "check" : "x"} />
                    <span>
                      {p.name} <span className="mono muted small">{p.keyEnv}</span>
                    </span>
                    {p.connecting ? (
                      <span className="muted small">Waiting for approval…</span>
                    ) : p.hasKey ? (
                      <button className="btn sm" onClick={() => saveKey(p.name, "")} title={`Remove ${p.keyEnv} from .env`}>
                        {p.connect ? "Disconnect" : "Remove key"}
                      </button>
                    ) : (
                      <span className="keybtns">
                        {p.connect && (
                          <button className="btn sm pri" onClick={() => connect(p.name)} title={`Sign in to ${p.name} in your browser; the key it hands back is saved for you`}>
                            Connect
                          </button>
                        )}
                        <button className="btn sm" onClick={() => (setEditing(editing === p.name ? "" : p.name), setDraft(""))} title="Paste a key">
                          Set key
                        </button>
                      </span>
                    )}
                    {editing === p.name && !p.hasKey && (
                      <form
                        className="keyform"
                        onSubmit={(e) => {
                          e.preventDefault();
                          if (draft.trim()) void saveKey(p.name, draft);
                        }}
                      >
                        <input type="password" autoFocus autoComplete="off" spellCheck={false} placeholder={p.keyEnv} value={draft} onChange={(e) => setDraft(e.target.value)} />
                        <button className="btn sm pri" type="submit" disabled={!draft.trim()}>
                          Save key
                        </button>
                        {keyPages[p.name] && (
                          <a href={keyPages[p.name]} target="_blank" rel="noopener noreferrer">
                            Get a key
                          </a>
                        )}
                      </form>
                    )}
                  </li>
                ))}
              </ul>
              {connecting && approveURL && (
                <p className="muted small">
                  Approve in the browser tab that opened. No tab?{" "}
                  <a href={approveURL} target="_blank" rel="noopener noreferrer">
                    Open the approval page
                  </a>
                  .
                </p>
              )}
              <p className="muted small">
                Keys are saved to <span className="mono">{settings.envFile}</span>, which git ignores and only you can read. Keys already in the editor's environment count too. This page never shows a key again.
              </p>
            </>
          )}
        </div>
        <div className="foot">
          <button className="btn" onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    </div>
  );
}
