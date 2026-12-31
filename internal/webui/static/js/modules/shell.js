function setPage(page) {
  if (page === "users" && state.currentUser?.role !== "admin") return;
  closeMobileNavigation();
  closeAccountMenu();
  state.page = page;
  state.selectedEvent = null;
  state.selectedCase = null;
  state.selectedCaseMaterialID = null;
  state.selectedSet = null;
  state.selectedSetItem = null;
  state.filter = "";
  if (page === "materials") state.materialTab = "materials";
  document.querySelectorAll(".nav-link, .account-menu-item[data-page]").forEach((el) => {
    el.classList.toggle("active", el.dataset.page === page);
  });
  renderPage();
}

function getNotifications() {
  const today = new Date().toISOString().slice(0, 10);
  const weekFromNow = new Date(Date.now() + 7 * 86400000).toISOString().slice(0, 10);
  const items = state.events
    .filter((event) => event.status === "confirmed" && event.starts_on >= today && event.starts_on <= weekFromNow)
    .map((event) => ({
      id: `event:${event.id}`,
      title: "Upcoming event",
      description: `${event.name} · ${shortDate(event.starts_on)}`,
      action: () => openPackingList(event.id)
    }));
  state.materials.filter((material) => material.total_quantity > 0 && material.available_now === 0)
    .forEach((material) => items.push({
      id: `stock:${material.id}`,
      title: "No stock available",
      description: `${material.name} is fully booked today`,
      action: () => setPage("materials")
    }));
  return items;
}

function updateNotifications() {
  const items = getNotifications();
  const unreadCount = items.filter((item) => !state.readNotifications.has(item.id)).length;
  const button = $("#notification-button");
  button.setAttribute("aria-label", unreadCount ? `Notifications, ${unreadCount} unread` : "Notifications");
  $("#notification-dot").hidden = unreadCount === 0;
  if (!$("#notification-panel").hidden) renderNotificationPanel(items);
}

function renderNotificationPanel(items = getNotifications()) {
  const list = $("#notification-list");
  list.innerHTML = items.length
    ? items.map((item) => `<button type="button" class="notification-item ${state.readNotifications.has(item.id) ? "" : "unread"}" data-action="open-notification" data-id="${escapeHTML(item.id)}"><strong>${escapeHTML(item.title)}</strong><span>${escapeHTML(item.description)}</span></button>`).join("")
    : `<div class="notification-empty">You're all caught up.</div>`;
}

function toggleNotifications() {
  const button = $("#notification-button");
  const panel = $("#notification-panel");
  panel.hidden = !panel.hidden;
  button.setAttribute("aria-expanded", String(!panel.hidden));
  if (!panel.hidden) renderNotificationPanel();
}

function markNotificationsRead() {
  getNotifications().forEach((item) => state.readNotifications.add(item.id));
  updateNotifications();
}

function openNotification(id) {
  const item = getNotifications().find((notification) => notification.id === id);
  if (!item) return;
  state.readNotifications.add(item.id);
  $("#notification-panel").hidden = true;
  $("#notification-button").setAttribute("aria-expanded", "false");
  updateNotifications();
  item.action();
}

function openPasswordModal() {
  const body = `<div class="form-grid">
    ${field("Current password", "current_password", "password", true, "", true)}
    ${field("New password", "new_password", "password", true, "At least 10 characters", true)}
    ${field("Confirm new password", "confirm_password", "password", true, "", true)}
  </div>`;
  openModal("Change password", "Your other active sessions will be signed out.", body, "Update password", async (event) => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    if (data.new_password !== data.confirm_password) {
      toast("New passwords do not match", true);
      return;
    }
    try {
      await api("/api/auth/password", {
        method: "PUT",
        body: JSON.stringify({ current_password: data.current_password, new_password: data.new_password })
      });
      closeModal();
      toast("Password updated");
    } catch (error) {
      toast(error.message, true);
    }
  });
}

function initializeWorkspace(user, csrfToken) {
  state.currentUser = user;
  setCSRFToken(csrfToken);
  $("#users-nav").hidden = user.role !== "admin";
  $("#import-nav").hidden = user.role !== "admin";
  $("#org-settings-nav").hidden = user.role !== "admin";
  $("#profile-username").textContent = user.username;
  $("#profile-avatar").textContent = getAvatarInitials(user);
  $("#profile-role").textContent = user.role === "admin" ? "Administrator" : "Normal user";
  $("#top-username").textContent = user.username;
}

function getAvatarInitials(user) {
  const first = user?.first_name?.trim() || "";
  const last = user?.last_name?.trim() || "";

  if (first || last) {
    return `${first.charAt(0)}${last.charAt(0)}`.toUpperCase();
  }

  return (user?.username?.trim() || "").slice(0, 2).toUpperCase();
}

async function signOut() {
  try {
    await api("/api/auth/logout", { method: "POST" });
  } catch (error) {
    toast(error.message, true);
  }
  window.location.replace("/login.html");
}

function closeAccountMenu(returnFocus = false) {
  const button = $("#account-menu-button");
  const menu = $("#account-menu");
  if (!button || !menu || menu.hidden) return;
  menu.hidden = true;
  button.setAttribute("aria-expanded", "false");
  if (returnFocus) button.focus();
}

function toggleAccountMenu() {
  const button = $("#account-menu-button");
  const menu = $("#account-menu");
  if (!button || !menu) return;
  const open = menu.hidden;
  menu.hidden = !open;
  button.setAttribute("aria-expanded", String(open));
}

const mobileNavigation = $("#main-sidebar");
const mobileNavigationToggle = $("#mobile-nav-toggle");
const mobileNavigationBackdrop = $("#mobile-nav-backdrop");

function syncMobileNavigation() {
  const isMobile = window.matchMedia("(max-width: 740px)").matches;
  const isOpen = mobileNavigation.classList.contains("is-open");
  mobileNavigation.inert = isMobile && !isOpen;
  mobileNavigation.setAttribute("aria-hidden", String(isMobile && !isOpen));
  if (!isMobile) {
    mobileNavigation.classList.remove("is-open");
    mobileNavigationBackdrop.hidden = true;
    mobileNavigationToggle.setAttribute("aria-expanded", "false");
  }
}

function closeMobileNavigation(returnFocus = false) {
  if (!mobileNavigation) return;
  mobileNavigation.classList.remove("is-open");
  mobileNavigationBackdrop.hidden = true;
  mobileNavigationToggle.setAttribute("aria-expanded", "false");
  mobileNavigationToggle.setAttribute("aria-label", "Open navigation");
  syncMobileNavigation();
  if (returnFocus) mobileNavigationToggle.focus();
}
document.querySelectorAll('.nav-card-toggle').forEach((toggle) => {
  toggle.addEventListener('click', () => {
    const panelId = toggle.getAttribute('aria-controls');
    const panel = panelId ? document.getElementById(panelId) : null;
    const isExpanded = toggle.getAttribute('aria-expanded') === 'true';

    toggle.setAttribute('aria-expanded', String(!isExpanded));
    if (panel) panel.hidden = isExpanded;
  });
});
function toggleMobileNavigation() {
  const isOpen = mobileNavigationToggle.getAttribute("aria-expanded") === "true";
  if (isOpen) {
    closeMobileNavigation(true);
    return;
  }
  mobileNavigation.classList.add("is-open");
  mobileNavigationBackdrop.hidden = false;
  mobileNavigationToggle.setAttribute("aria-expanded", "true");
  mobileNavigationToggle.setAttribute("aria-label", "Close navigation");
  syncMobileNavigation();
  $("#mobile-nav-close").focus();
}

$("#today-label").textContent = new Date().toLocaleDateString(undefined, { weekday: "short", day: "numeric", month: "short", year: "numeric" });
$("#notification-button").addEventListener("click", toggleNotifications);
$("#logout-button").addEventListener("click", signOut);
$("#change-password-button").addEventListener("click", () => {
  closeMobileNavigation();
  openPasswordModal();
});
$("#account-security-button").addEventListener("click", () => {
  closeMobileNavigation();
  closeAccountMenu();
  window.EventkitSecurity.open("settings");
});
$("#account-menu-button").addEventListener("click", toggleAccountMenu);
$("#account-menu").addEventListener("click", (event) => {
  if (event.target.closest(".account-menu-item")) {
    closeAccountMenu();
    closeMobileNavigation();
  }
});
mobileNavigationToggle.addEventListener("click", toggleMobileNavigation);
$("#mobile-nav-close").addEventListener("click", () => closeMobileNavigation(true));
mobileNavigationBackdrop.addEventListener("click", () => closeMobileNavigation(true));
window.addEventListener("resize", syncMobileNavigation);
syncMobileNavigation();

api("/api/auth/me").then((session) => {
  const user = session.user;
  initializeWorkspace(user, session.csrf_token);
  const mustChangePassword = user.MustChangePassword ?? user.must_change_password;
  const hasSecondFactor = (user.TOTPEnabled ?? user.totp_enabled) || (user.PasskeyEnabled ?? user.passkey_enabled);
  const mfaVerified = user.MFAVerified ?? user.mfa_verified;
  if (mustChangePassword || !hasSecondFactor || !mfaVerified) {
    window.EventkitSecurity.open("required", (verifiedUser, csrfToken) => {
      initializeWorkspace(verifiedUser, csrfToken);
      $("#app-shell").hidden = false;
      return renderPage();
    });
    return;
  }
  $("#app-shell").hidden = false;
  return renderPage();
}).catch((error) => {
  if (!window.location.pathname.endsWith("/login.html")) {
    toast(error.message, true);
  }
});