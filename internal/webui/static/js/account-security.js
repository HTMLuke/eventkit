let title;
let description;
let content;
let errorBox;
let closeButton;
let securityMode = "settings";
let requiredComplete = null;
let canDismiss = false;
let returnFocus = null;
(() => {
const { api: sharedAPI, escapeHTML, setCSRFToken } = window.Eventkit;
let currentUser = null;
let enrollment = null;
let passkeys = [];

const api = (url, options = {}) => sharedAPI(url, options, {
  onUnauthorized: () => window.location.replace("/login.html?expired=1")
});

function showError(message) {
  if (message === "verify your second factor again before viewing or changing security settings") {
    errorBox.textContent = "";
    errorBox.hidden = true;
    loadSecurityState().catch((error) => showError(error.message));
    return;
  }
  errorBox.textContent = message;
  errorBox.hidden = !message;
}

function renderPasswordChange() {
  title.textContent = "Change your password";
  description.textContent = "For your security, choose a new password before continuing.";
  content.innerHTML = `
    <form id="password-form" class="login-form">
      <label class="field"><span>Current password</span><input class="form-control" name="current_password" type="password" autocomplete="current-password" required></label>
      <label class="field"><span>New password (at least 10 characters)</span><input class="form-control" name="new_password" type="password" minlength="10" maxlength="128" autocomplete="new-password" required></label>
      <label class="field"><span>Confirm new password</span><input class="form-control" name="confirm_password" type="password" minlength="10" maxlength="128" autocomplete="new-password" required></label>
      <button class="button button-primary" type="submit">Update password</button>
    </form>`;
  content.querySelector("#password-form").addEventListener("submit", changePassword);
}

async function changePassword(event) {
  event.preventDefault();
  showError("");
  const form = event.currentTarget;
  const data = Object.fromEntries(new FormData(form));
  if (data.new_password !== data.confirm_password) {
    showError("The new passwords do not match.");
    return;
  }
  const button = form.querySelector("button");
  button.disabled = true;
  try {
    await api("/api/auth/password", {
      method: "PUT",
      body: JSON.stringify({ current_password: data.current_password, new_password: data.new_password })
    });
    await loadSecurityState();
  } catch (error) {
    showError(error.message);
  } finally {
    button.disabled = false;
  }
}

function renderTOTPSetup() {
  title.textContent = "Set up two-factor authentication";
  description.textContent = "Scan the QR code with an authenticator app, then enter its six-digit code.";
  content.innerHTML = `
    <button id="begin-totp" class="button button-primary security-action" type="button">Set up authenticator</button>
    <p class="security-help">Use an authenticator such as Google Authenticator, Microsoft Authenticator, or 1Password.</p>`;
  content.querySelector("#begin-totp").addEventListener("click", beginTOTPSetup);
}

async function beginTOTPSetup(event) {
  const button = event.currentTarget;
  button.disabled = true;
  showError("");
  try {
    enrollment = await api("/api/auth/totp/setup", { method: "POST", body: "{}" });
    if (typeof enrollment.qr_code_data_url !== "string" ||
        !/^data:image\/png;base64,[A-Za-z0-9+/]+={0,2}$/.test(enrollment.qr_code_data_url)) {
      throw new Error("The authenticator QR code could not be loaded safely.");
    }
    content.innerHTML = `
      <div id="totp-qr-container"></div>
      <p class="security-help">If you cannot scan the QR code, enter this key manually:</p>
      <code class="totp-secret"></code>
      <p class="security-help">Enter the current six-digit code from your authenticator app to finish setup.</p>
      <form id="totp-verify-form" class="login-form">
        <label class="field"><span>Authenticator code</span><input class="form-control" name="code" type="text" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required autofocus></label>
        <button class="button button-primary" type="submit">Verify and continue</button>
      </form>`;
    const qrImage = document.createElement("img");
    qrImage.className = "totp-qr";
    qrImage.alt = "Authenticator setup QR code";
    qrImage.src = enrollment.qr_code_data_url;
    content.querySelector("#totp-qr-container").append(qrImage);
    content.querySelector(".totp-secret").textContent = enrollment.secret;
    content.querySelector("#totp-verify-form").addEventListener("submit", verifyTOTP);
  } catch (error) {
    showError(error.message);
    button.disabled = false;
  }
}

function renderTOTPChallenge() {
  const hasPasskey = currentUser.PasskeyEnabled ?? currentUser.passkey_enabled;
  title.textContent = "Two-factor authentication";
  description.textContent = "Enter the six-digit code from your authenticator app to continue.";
  content.innerHTML = `
    <form id="totp-verify-form" class="login-form">
      <label class="field"><span>Authenticator code</span><input class="form-control" name="code" type="text" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required autofocus></label>
      <button class="button button-primary" type="submit">Verify</button>
    </form>
    ${hasPasskey ? '<button id="switch-to-passkey" class="button button-secondary security-action" type="button">Use passkey instead</button>' : ""}`;
  content.querySelector("#totp-verify-form").addEventListener("submit", verifyTOTP);
  const passkeyButton = content.querySelector("#switch-to-passkey");
  if (passkeyButton) passkeyButton.addEventListener("click", renderPasskeyChallenge);
}

function renderMFAEnrollment() {
  title.textContent = "Set up two-factor authentication";
  description.textContent = "Choose an authenticator app or a FIDO2 passkey as your second factor.";
  content.innerHTML = `
    <div class="security-actions">
      <button id="choose-totp" class="button button-primary" type="button">Set up authenticator</button>
      <button id="choose-passkey" class="button button-primary" type="button">Set up passkey</button>
    </div>
    <p class="security-help">Your password remains required at every login. You can add the other method later.</p>`;
  content.querySelector("#choose-totp").addEventListener("click", renderTOTPSetup);
  content.querySelector("#choose-passkey").addEventListener("click", renderPasskeySetup);
}

function renderMFAChallenge(stepUp = false) {
  const hasTOTP = currentUser.TOTPEnabled ?? currentUser.totp_enabled;
  const hasPasskey = currentUser.PasskeyEnabled ?? currentUser.passkey_enabled;
  title.textContent = "Two-factor authentication";
  description.textContent = stepUp
    ? "Verify again with your authenticator app or passkey to manage account security."
    : "Verify with your authenticator app or passkey to continue.";
  if (hasTOTP && hasPasskey) {
    content.innerHTML = `
      <div class="security-actions">
        <button id="use-totp" class="button button-secondary" type="button">Use authenticator</button>
        <button id="use-passkey" class="button button-primary" type="button">Use passkey</button>
      </div>`;
    content.querySelector("#use-totp").addEventListener("click", renderTOTPChallenge);
    content.querySelector("#use-passkey").addEventListener("click", renderPasskeyChallenge);
  } else if (hasPasskey) {
    renderPasskeyChallenge();
  } else {
    renderTOTPChallenge();
  }
}

function renderAccountFactors() {
  const hasTOTP = currentUser.TOTPEnabled ?? currentUser.totp_enabled;
  const hasPasskey = currentUser.PasskeyEnabled ?? currentUser.passkey_enabled;
  const canRemovePasskey = hasTOTP || passkeys.length > 1;
  title.textContent = "Account security";
  description.textContent = "Add or remove the second-factor options available for your next sign-in.";
  content.innerHTML = `
    <section class="security-factor-section">
      <h2>Authenticator app</h2>
      <p class="security-help">${hasTOTP ? "Enabled" : "Not set up"}</p>
      ${hasTOTP && passkeys.length ? '<button id="remove-totp" class="button button-secondary button-small" type="button">Remove authenticator</button>' : ""}
      ${hasTOTP && !passkeys.length ? '<p class="security-help">Add a passkey before removing your authenticator. At least one second factor must remain enabled.</p>' : ""}
    </section>
    <section class="security-factor-section">
      <h2>Passkeys</h2>
      ${hasPasskey && passkeys.length ? `<div class="security-factor-list">${passkeys.map((passkey) => `
        <div class="security-factor">
          <span>${escapeHTML(passkey.label)}</span>
          ${canRemovePasskey ? `<button class="button button-secondary button-small" type="button" data-delete-passkey="${escapeHTML(passkey.id)}">Remove</button>` : '<span class="security-help">Keep at least one second factor</span>'}
        </div>`).join("")}</div>` : '<p class="security-help">No passkeys set up.</p>'}
    </section>
    <div class="security-actions">
      ${hasTOTP ? "" : '<button id="add-totp" class="button button-secondary" type="button">Set up authenticator</button>'}
      <button id="add-passkey" class="button button-primary" type="button">${hasPasskey ? "Add another passkey" : "Set up passkey"}</button>
    </div>`;
  const totpButton = content.querySelector("#add-totp");
  if (totpButton) totpButton.addEventListener("click", renderTOTPSetup);
  content.querySelector("#add-passkey").addEventListener("click", renderPasskeySetup);
  const removeTOTPButton = content.querySelector("#remove-totp");
  if (removeTOTPButton) removeTOTPButton.addEventListener("click", removeTOTP);
  content.querySelectorAll("[data-delete-passkey]").forEach((button) => {
    button.addEventListener("click", removePasskey);
  });
}

async function removeTOTP(event) {
  if (!window.confirm("Remove your authenticator app? You must keep at least one other second factor.")) return;
  const button = event.currentTarget;
  button.disabled = true;
  showError("");
  try {
    await api("/api/auth/totp", { method: "DELETE" });
    await loadSecurityState();
  } catch (error) {
    showError(error.message);
    button.disabled = false;
  }
}

async function removePasskey(event) {
  const button = event.currentTarget;
  if (!window.confirm("Remove this passkey? You must keep at least one other second factor.")) return;
  button.disabled = true;
  showError("");
  try {
    await api(`/api/auth/passkeys/${encodeURIComponent(button.dataset.deletePasskey)}`, { method: "DELETE" });
    await loadSecurityState();
  } catch (error) {
    showError(error.message);
    button.disabled = false;
  }
}

function decodeBase64URL(value) {
  const base64 = value.replace(/-/g, "+").replace(/_/g, "/");
  const padded = base64 + "=".repeat((4 - base64.length % 4) % 4);
  const binary = atob(padded);
  return Uint8Array.from(binary, (character) => character.charCodeAt(0));
}

function encodeBase64URL(buffer) {
  const bytes = new Uint8Array(buffer);
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

function parseCreationOptions(options) {
  if (PublicKeyCredential.parseCreationOptionsFromJSON) {
    return PublicKeyCredential.parseCreationOptionsFromJSON(options.publicKey);
  }
  const publicKey = { ...options.publicKey, challenge: decodeBase64URL(options.publicKey.challenge) };
  publicKey.user = { ...publicKey.user, id: decodeBase64URL(options.publicKey.user.id) };
  publicKey.excludeCredentials = (publicKey.excludeCredentials || []).map((item) => ({
    ...item, id: decodeBase64URL(item.id)
  }));
  return publicKey;
}

function parseRequestOptions(options) {
  if (PublicKeyCredential.parseRequestOptionsFromJSON) {
    return PublicKeyCredential.parseRequestOptionsFromJSON(options.publicKey);
  }
  const publicKey = { ...options.publicKey, challenge: decodeBase64URL(options.publicKey.challenge) };
  publicKey.allowCredentials = (publicKey.allowCredentials || []).map((item) => ({
    ...item, id: decodeBase64URL(item.id)
  }));
  return publicKey;
}

function serializeCredential(credential) {
  if (typeof credential.toJSON === "function") return credential.toJSON();
  const response = credential.response;
  const serializedResponse = {
    clientDataJSON: encodeBase64URL(response.clientDataJSON)
  };
  if (response.attestationObject) {
    serializedResponse.attestationObject = encodeBase64URL(response.attestationObject);
  } else {
    serializedResponse.authenticatorData = encodeBase64URL(response.authenticatorData);
    serializedResponse.signature = encodeBase64URL(response.signature);
    if (response.userHandle) serializedResponse.userHandle = encodeBase64URL(response.userHandle);
  }
  if (response.getTransports) serializedResponse.transports = response.getTransports();
  return {
    id: credential.id,
    rawId: encodeBase64URL(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment,
    response: serializedResponse,
    clientExtensionResults: credential.getClientExtensionResults()
  };
}

async function postPasskeyCredential(endpoint, credential) {
  await api(endpoint, {
    method: "POST",
    body: JSON.stringify(serializeCredential(credential))
  });
}

function renderPasskeySetup() {
  title.textContent = "Set up a passkey";
  description.textContent = "Choose Windows Hello or a device passkey, or use a FIDO2 security key such as a YubiKey.";
  content.innerHTML = `
    <button id="begin-passkey" class="button button-primary security-action" type="button">Create passkey</button>
    <p class="security-help">On Linux, Chrome can offer Google Password Manager; compatible browsers can also use FIDO2 keys. Google Password Manager syncs passkeys with your Google Account, unlike device-bound Windows Hello credentials. iPhone, iPad and Android browsers can use their system passkey provider. A YubiKey must support discoverable credentials and user verification. Phones connecting to this server need its HTTPS address and matching passkey domain configuration; localhost works only on the same device.</p>`;
  content.querySelector("#begin-passkey").addEventListener("click", beginPasskeyRegistration);
}

async function beginPasskeyRegistration(event) {
  const button = event.currentTarget;
  button.disabled = true;
  showError("");
  try {
    if (!window.PublicKeyCredential || !navigator.credentials?.create) {
      throw new Error("This browser does not support passkeys.");
    }
    const options = await api("/api/auth/passkeys/register/begin", { method: "POST", body: "{}" });
    const credential = await navigator.credentials.create({ publicKey: parseCreationOptions(options) });
    if (!credential) throw new Error("Passkey creation was cancelled.");
    await postPasskeyCredential("/api/auth/passkeys/register/finish", credential);
    renderPasskeyNaming(credential.id);
  } catch (error) {
    showError(error.message);
    button.disabled = false;
  }
}

function renderPasskeyNaming(credentialID) {
  title.textContent = "Name your passkey";
  description.textContent = "Give this passkey a name so you can recognize it later.";
  content.innerHTML = `
    <form id="passkey-name-form" class="login-form">
      <label class="field"><span>Passkey name</span><input class="form-control" name="label" type="text" maxlength="64" autocomplete="off" placeholder="e.g. Android phone" required></label>
      <button class="button button-primary" type="submit">Save name</button>
      <button id="skip-passkey-name" class="button button-secondary" type="button">Skip for now</button>
    </form>`;
  const form = content.querySelector("#passkey-name-form");
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const button = form.querySelector('[type="submit"]');
    button.disabled = true;
    showError("");
    try {
      const label = new FormData(form).get("label");
      await api(`/api/auth/passkeys/${encodeURIComponent(credentialID)}`, {
        method: "PATCH",
        body: JSON.stringify({ label })
      });
      await loadSecurityState();
    } catch (error) {
      showError(error.message);
      button.disabled = false;
    }
  });
  content.querySelector("#skip-passkey-name").addEventListener("click", () => {
    loadSecurityState().catch((error) => showError(error.message));
  });
  form.querySelector("input").focus();
}

function renderPasskeyChallenge() {
  const hasTOTP = currentUser.TOTPEnabled ?? currentUser.totp_enabled;
  title.textContent = "Passkey verification";
  description.textContent = "Confirm with your security key or device screen lock to continue.";
  content.innerHTML = `
    <button id="verify-passkey" class="button button-primary security-action" type="button">Continue with passkey</button>
    <p class="security-help">Your password was already verified and is still required at every login.</p>
    ${hasTOTP ? '<button id="switch-to-totp" class="button button-secondary security-action" type="button">Use authenticator instead</button>' : ""}`;
  content.querySelector("#verify-passkey").addEventListener("click", verifyPasskey);
  const totpButton = content.querySelector("#switch-to-totp");
  if (totpButton) totpButton.addEventListener("click", renderTOTPChallenge);
}

async function verifyPasskey(event) {
  const button = event.currentTarget;
  button.disabled = true;
  showError("");
  try {
    if (!window.PublicKeyCredential || !navigator.credentials?.get) {
      throw new Error("This browser does not support passkeys.");
    }
    const options = await api("/api/auth/passkeys/login/begin", { method: "POST", body: "{}" });
    const credential = await navigator.credentials.get({ publicKey: parseRequestOptions(options) });
    if (!credential) throw new Error("Passkey verification was cancelled.");
    await postPasskeyCredential("/api/auth/passkeys/login/finish", credential);
    await loadSecurityState();
  } catch (error) {
    showError(error.message);
    button.disabled = false;
  }
}

async function verifyTOTP(event) {
  event.preventDefault();
  showError("");
  const form = event.currentTarget;
  const button = form.querySelector("button");
  button.disabled = true;
  try {
    const data = Object.fromEntries(new FormData(form));
    await api("/api/auth/totp/verify", {
      method: "POST",
      body: JSON.stringify({ code: data.code })
    });
    await loadSecurityState();
  } catch (error) {
    showError(error.message);
    button.disabled = false;
  }
}

async function loadSecurityState() {
  showError("");
  const session = await api("/api/auth/me");
  currentUser = session.user;
  setCSRFToken(session.csrf_token);
  const mustChangePassword = currentUser.MustChangePassword ?? currentUser.must_change_password;
  const totpEnabled = currentUser.TOTPEnabled ?? currentUser.totp_enabled;
  const passkeyEnabled = currentUser.PasskeyEnabled ?? currentUser.passkey_enabled;
  const mfaVerified = currentUser.MFAVerified ?? currentUser.mfa_verified;
  const mfaVerifiedRecently = currentUser.MFAVerifiedRecently ?? currentUser.mfa_verified_recently;
  if (mustChangePassword) {
    renderPasswordChange();
  } else if (!totpEnabled && !passkeyEnabled) {
    renderMFAEnrollment();
  } else if (!mfaVerified || (securityMode === "settings" && !mfaVerifiedRecently)) {
    renderMFAChallenge(mfaVerified);
  } else if (securityMode === "settings") {
    passkeys = await api("/api/auth/passkeys");
    renderAccountFactors();
  } else {
    const complete = requiredComplete;
    requiredComplete = null;
    closeSecurityModal(true);
    if (complete) complete(currentUser, session.csrf_token);
    return;
  }
  content.querySelector("input, button")?.focus();
}

function closeSecurityModal(force = false) {
  if (!force && !canDismiss) return;
  document.querySelector("#security-modal-root").replaceChildren();
  if (returnFocus?.isConnected) returnFocus.focus();
  returnFocus = null;
  canDismiss = false;
}

function openSecurityModal(mode, onComplete = null) {
  securityMode = mode;
  requiredComplete = onComplete;
  canDismiss = mode === "settings";
  returnFocus = mode === "settings" ? document.querySelector("#account-menu-button") : null;
  const root = document.querySelector("#security-modal-root");
  root.innerHTML = `<div class="modal-backdrop" id="security-backdrop">
    <section class="modal security-modal" role="dialog" aria-modal="true" aria-labelledby="security-title" aria-describedby="security-description">
      <header class="modal-header">
        <div><h2 id="security-title"></h2><p id="security-description"></p></div>
        <button id="security-close" class="modal-close" type="button" aria-label="Close account security">×</button>
      </header>
      <div class="modal-body">
        <div id="security-content" class="security-content" aria-live="polite"></div>
        <div id="security-error" class="login-error" role="alert" hidden></div>
      </div>
    </section>
  </div>`;
  title = root.querySelector("#security-title");
  description = root.querySelector("#security-description");
  content = root.querySelector("#security-content");
  errorBox = root.querySelector("#security-error");
  closeButton = root.querySelector("#security-close");
  closeButton.hidden = !canDismiss;
  closeButton.addEventListener("click", () => closeSecurityModal());
  const backdrop = root.querySelector("#security-backdrop");
  backdrop.tabIndex = -1;
  backdrop.addEventListener("click", (event) => {
    if (event.target === backdrop) closeSecurityModal();
  });
  root.addEventListener("keydown", (event) => {
    if (event.key === "Escape") {
      closeSecurityModal();
      return;
    }
    if (event.key !== "Tab") return;
    const controls = [...root.querySelectorAll("button:not([hidden]):not(:disabled), input:not(:disabled)")];
    if (!controls.length) return;
    if (event.shiftKey && document.activeElement === controls[0]) {
      event.preventDefault();
      controls.at(-1).focus();
    } else if (!event.shiftKey && document.activeElement === controls.at(-1)) {
      event.preventDefault();
      controls[0].focus();
    }
  });
  loadSecurityState().catch((error) => showError(error.message));
}

window.EventkitSecurity = { open: openSecurityModal };
})();
