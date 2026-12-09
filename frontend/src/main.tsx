import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import { api } from "./lib/api";
import "./index.css";

function reportFrontendError(source: string, message: string, stack = "") {
  api.logFrontendError(source, message, stack).catch(() => {});
}

window.addEventListener("error", (ev) => {
  const err = ev.error as Error | undefined;
  const msg = ev.message || (err ? err.message : "Erro de runtime desconhecido");
  const stack = err?.stack || `${ev.filename || ""}:${ev.lineno || 0}:${ev.colno || 0}`;
  reportFrontendError("window.error", msg, stack);
});

window.addEventListener("unhandledrejection", (ev) => {
  const reason = ev.reason;
  const msg =
    reason instanceof Error
      ? reason.message
      : typeof reason === "string"
      ? reason
      : String(reason);
  const stack = reason instanceof Error ? reason.stack || "" : "";
  reportFrontendError("unhandledrejection", msg, stack);
});

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>
);
