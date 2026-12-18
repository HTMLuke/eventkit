(() => {
  let csrfToken = "";

  function setCSRFToken(token) {
    csrfToken = typeof token === "string" ? token : "";
  }

  async function api(url, options = {}, handlers = {}) {
    const method = (options.method || "GET").toUpperCase();
    const headers = {
      ...(options.body instanceof FormData ? {} : { "Content-Type": "application/json" }),
      ...(options.headers || {})
    };
    const requestPath = new URL(url, window.location.href).pathname;
    if (!["GET", "HEAD", "OPTIONS"].includes(method) &&
        requestPath !== "/api/auth/login" && csrfToken) {
      headers["X-CSRF-Token"] = csrfToken;
    }

    const response = await fetch(url, {
      ...options,
      credentials: "same-origin",
      cache: "no-store",
      headers
    });
    if (response.status === 204) return null;

    let body = {};
    try {
      body = await response.json();
    } catch {
      body = {};
    }
    if (!response.ok) {
      if (response.status === 401) handlers.onUnauthorized?.();
      const error = new Error(body.error || `Request failed (${response.status})`);
      error.status = response.status;
      error.conflicts = Array.isArray(body.conflicts) ? body.conflicts : [];
      throw error;
    }
    return body;
  }

  function escapeHTML(value = "") {
    return String(value).replace(/[&<>"']/g, (character) => ({
      "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"
    }[character]));
  }

  window.Eventkit = Object.freeze({ api, escapeHTML, setCSRFToken });
})();
