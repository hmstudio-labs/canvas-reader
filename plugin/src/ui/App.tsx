import { useEffect, useRef, useState } from "react";

const RECONNECT_DELAY_MS = 1500;

// Config panel editor defaults; applied values fall back to these too.
const DEFAULT_HOST = "127.0.0.1";
const DEFAULT_PORT = "1994";

export default function App() {
  const [connected, setConnected] = useState(false);
  const [fileName, setFileName] = useState("—");
  const [pageName, setPageName] = useState("—");
  const [selectionCount, setSelectionCount] = useState(0);
  const [activeRequests, setActiveRequests] = useState<Set<string>>(new Set());
  const [serverHost, setServerHost] = useState(DEFAULT_HOST);
  const [serverPort, setServerPort] = useState(DEFAULT_PORT);
  const [showSettings, setShowSettings] = useState(false);
  const [editHost, setEditHost] = useState(DEFAULT_HOST);
  const [editPort, setEditPort] = useState(DEFAULT_PORT);

  // Socket + timing live in refs (imperative lifecycle), while a mirror ref
  // keeps the current address readable from the connect closure without
  // re-binding every render.
  const socketRef = useRef<WebSocket | null>(null);
  const reconnectTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const configLoadedRef = useRef(false);
  const serverRef = useRef({ host: DEFAULT_HOST, port: DEFAULT_PORT });

  const isWorking = activeRequests.size > 0;

  const applyServerAddress = (host: string, port: string) => {
    serverRef.current = { host, port };
    setServerHost(host);
    setServerPort(port);
  };

  function connect() {
    // Detach the old handler before closing so its onclose doesn't fire
    // after we've already registered a new socket, which would drop the
    // fresh reference and silently kill the connection.
    const previous = socketRef.current;
    if (previous) {
      previous.onclose = null;
      previous.close();
    }

    const address = serverRef.current;
    const ws = new WebSocket(`ws://${address.host}:${address.port}/ws`);
    socketRef.current = ws;

    ws.onopen = () => {
      setConnected(true);
      parent.postMessage({ pluginMessage: { type: "ui-ready" } }, "*");
    };

    ws.onclose = () => {
      if (socketRef.current !== ws) return; // stale handler — a newer connect() took over
      setConnected(false);
      socketRef.current = null;
      setActiveRequests(new Set());
      if (reconnectTimerRef.current === null) {
        reconnectTimerRef.current = setTimeout(() => {
          reconnectTimerRef.current = null;
          connect();
        }, RECONNECT_DELAY_MS);
      }
    };

    ws.onerror = () => {
      setConnected(false);
    };

    ws.onmessage = (event) => {
      try {
        const payload = JSON.parse(event.data);
        if (payload.requestId) {
          setActiveRequests((current) => new Set(current).add(payload.requestId));
        }
        parent.postMessage({ pluginMessage: { type: "server-request", payload } }, "*");
      } catch {
        // ignore malformed frames
      }
    };
  }

  useEffect(() => {
    const handleMessage = (event: MessageEvent) => {
      const msg = event.data?.pluginMessage;
      if (!msg) return;

      if (msg.type === "ws_config") {
        applyServerAddress(msg.host ?? DEFAULT_HOST, msg.port ?? DEFAULT_PORT);
        if (!configLoadedRef.current) {
          configLoadedRef.current = true;
          connect();
        }
        return;
      }

      if (msg.type === "plugin-status") {
        setFileName(msg.payload.fileName);
        setPageName(msg.payload.pageName ?? "—");
        setSelectionCount(msg.payload.selectionCount);
        return;
      }

      if ("requestId" in msg) {
        if (msg.type !== "progress_update") {
          setActiveRequests((current) => {
            const next = new Set(current);
            next.delete(msg.requestId);
            return next;
          });
        }
        const socket = socketRef.current;
        if (socket?.readyState === WebSocket.OPEN) {
          socket.send(JSON.stringify(msg));
        }
      }
    };

    window.addEventListener("message", handleMessage);

    // Ask the plugin core for the stored address; connect() runs once the
    // reply (ws_config) arrives.
    parent.postMessage({ pluginMessage: { type: "get_ws_config" } }, "*");

    // If the core never replies (dev/hot-reload without a core), fall back
    // to the defaults after a short grace period.
    const fallback = setTimeout(() => {
      if (!configLoadedRef.current) {
        configLoadedRef.current = true;
        connect();
      }
    }, 500);

    return () => {
      clearTimeout(fallback);
      window.removeEventListener("message", handleMessage);
      if (reconnectTimerRef.current !== null) clearTimeout(reconnectTimerRef.current);
      if (socketRef.current) socketRef.current.close();
    };
  }, []);

  const openSettings = () => {
    setEditHost(serverHost);
    setEditPort(serverPort);
    setShowSettings(true);
  };

  const applySettings = () => {
    const host = editHost.trim() || DEFAULT_HOST;
    const parsed = parseInt(editPort, 10);
    const port = parsed > 0 && parsed <= 65535 ? String(parsed) : DEFAULT_PORT;
    applyServerAddress(host, port);
    // Persist via the plugin core (figma.clientStorage) — localStorage does
    // not exist inside Figma's data: URL environment.
    parent.postMessage(
      { pluginMessage: { type: "save_ws_config", host, port } },
      "*",
    );
    setShowSettings(false);
    // Drop any pending reconnect and dial the new address immediately.
    if (reconnectTimerRef.current !== null) {
      clearTimeout(reconnectTimerRef.current);
      reconnectTimerRef.current = null;
    }
    connect();
  };

  const handleKeydown = (event: React.KeyboardEvent) => {
    if (event.key === "Enter") applySettings();
    if (event.key === "Escape") setShowSettings(false);
  };

  return (
    <div className="container">
      <div className="info-section">
        <div className="info-row">
          <span className="info-label">File</span>
          <span className="info-value" title={fileName}>{fileName}</span>
        </div>
        <div className="info-row">
          <span className="info-label">Page</span>
          <span className="info-value" title={pageName}>{pageName}</span>
        </div>
        <div className="info-row">
          <span className="info-label">Selection</span>
          <span className="info-value">{selectionCount} node(s)</span>
        </div>
      </div>
      {isWorking && (
        <div className="working-banner">
          <span className="spinner" />
          <span>AI is working…</span>
        </div>
      )}
      <div className="footer">
        {/* Row 1: server address (left) + connection badge (right) */}
        <div className="footer-row">
          {showSettings ? (
            <div className="settings-panel">
              <input
                className="addr-input"
                value={editHost}
                placeholder={DEFAULT_HOST}
                onChange={(e) => setEditHost(e.target.value)}
                onKeyDown={handleKeydown}
              />
              <span className="addr-sep">:</span>
              <input
                className="port-input"
                value={editPort}
                placeholder={DEFAULT_PORT}
                onChange={(e) => setEditPort(e.target.value)}
                onKeyDown={handleKeydown}
              />
              <button className="apply-btn" onClick={applySettings} title="Apply">✓</button>
              <button className="cancel-btn" onClick={() => setShowSettings(false)} title="Cancel">✕</button>
            </div>
          ) : (
            <button
              className="server-addr"
              onClick={openSettings}
              title="Click to configure server address"
            >{serverHost}:{serverPort}</button>
          )}
          <div className={"badge " + (connected ? "connected" : "disconnected")}>
            <span className={"dot" + (connected ? " connected" : "")} />
            <span>{connected ? "Connected" : "Disconnected"}</span>
          </div>
        </div>
      </div>
    </div>
  );
}
