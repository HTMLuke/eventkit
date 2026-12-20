const state = { page: "dashboard", events: [], materials: [], cases: [], tags: [], documents: [], users: [], currentUser: null, selectedEvent: null, selectedCase: null, selectedCaseMaterialID: null, filter: "", tagFilter: "", caseMaterialSearch: "", eventMaterialSearch: "", caseShowAssigned: document.cookie.split("; ").some((c) => c === "eventkit_case_show_assigned=true"), materialTab: "materials", readNotifications: new Set() };
const titles = {
  dashboard: ["Overview", "Here’s your event operation at a glance."],
  materials: ["Materials", "Keep track of your rental inventory and availability."],
  cases: ["Cases", "Manage transport and storage cases with 6-digit IDs."],
  events: ["Events & packing", "Plan upcoming jobs and build the packing lists."],
  documents: ["Quotes & invoices", "Create customer documents and export UBL XML."],
  users: ["User management", "Create and update normal user accounts."],
  settings: ["Workspace settings", "Organization details and EN 16931 billing defaults."]
};

const $ = (selector) => document.querySelector(selector);
const { escapeHTML, setCSRFToken } = window.Eventkit;
const money = (cents, currency = "EUR") => new Intl.NumberFormat(undefined, {
  style: "currency", currency, maximumFractionDigits: 2
}).format((cents || 0) / 100);
const date = (value) => new Date(`${value}T12:00:00`);
const shortDate = (value) => date(value).toLocaleDateString(undefined, { day: "2-digit", month: "short" });
const monthDay = (value) => ({ day: date(value).toLocaleDateString(undefined, { day: "2-digit" }), month: date(value).toLocaleDateString(undefined, { month: "short" }) });

const api = (url, options = {}) => window.Eventkit.api(url, options, {
  onUnauthorized: () => window.location.replace("/login.html?expired=1")
});

function openTagModal() {
  openModal("Add a tag", "Create a tag to classify materials and group invoices.", `<div class="form-grid">${field("Tag name", "name", "text", true, "e.g. Lighting", true)}</div>`, "Add tag", async (event) => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    try {
      await api("/api/tags", { method: "POST", body: JSON.stringify({ name: data.name }) });
      closeModal(); toast("Tag added"); await renderPage();
    } catch (error) { toast(error.message, true); }
  });
}

function toast(message, error = false) {
  const el = $("#toast");
  el.textContent = message;
  el.className = `toast show${error ? " error" : ""}`;
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => { el.className = "toast"; }, 2800);
}

function setPage(page) {
  if (page === "users" && state.currentUser?.role !== "admin") return;
  closeMobileNavigation();
  closeAccountMenu();
  state.page = page;
  state.selectedEvent = null;
  state.filter = "";
  if (page === "materials") state.materialTab = "materials";
  document.querySelectorAll(".nav-link, .account-menu-item[data-page]").forEach((el) => {
    el.classList.toggle("active", el.dataset.page === page);
  });
  renderPage();
}

async function loadCommon() {
  const [materials, events, documents, tags, cases] = await Promise.all([
    api("/api/materials"), api("/api/events"), api("/api/documents"), api("/api/tags"), api("/api/cases")
  ]);
  state.materials = materials;
  state.events = events;
  state.documents = documents;
  state.tags = tags;
  state.cases = cases;
  updateNotifications();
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

async function renderPage() {
  const [title, subtitle] = titles[state.page];
  const headingTitle = state.page === "dashboard"
    ? `Welcome back, ${escapeHTML(state.currentUser?.username || "")}`
    : title;
  $("#breadcrumb-current").textContent = state.selectedEvent ? "Packing list" : title;
  $("#page-heading").innerHTML = state.selectedEvent ? "" : `
    <div><h1>${headingTitle}</h1><p>${subtitle}</p></div>
    <div class="heading-actions">${headingButtons()}</div>`;
  try {
    await loadCommon();
    $("#nav-material-count").textContent = state.materials.length || "";
    if (state.selectedEvent) return await renderPackingList();
    if (state.page === "dashboard") return await renderDashboard();
    if (state.page === "materials") return renderMaterials();
    if (state.page === "cases") return state.selectedCase ? await renderCaseDetail() : renderCases();
    if (state.page === "events") return renderEvents();
    if (state.page === "documents") return renderDocuments();
    if (state.page === "users") {
      state.users = await api("/api/users");
      return renderUsersPage();
    }
  } catch (error) {
    $("#content").innerHTML = `<section class="panel empty-state"><strong>Couldn’t load your workspace</strong>${escapeHTML(error.message)}<br><br><button class="button button-secondary" data-action="retry">Try again</button></section>`;
  }
}

function headingButtons() {
  if (state.page === "users") return `<button class="button button-primary" data-action="add-user">＋ Add user</button>`;
  if (state.page === "materials" && state.materialTab === "tags") return `<button class="button button-primary" data-action="add-tag">＋ Add tag</button>`;
  if (state.page === "materials") return `<button class="button button-primary" data-action="add-material">＋ Add material</button>`;
  if (state.page === "cases") return `<button class="button button-primary" data-action="add-case">＋ New case</button>`;
  if (state.page === "events") return `<button class="button button-primary" data-action="add-event">＋ New event</button>`;
  if (state.page === "documents") return `<button class="button button-secondary" data-action="add-quote">＋ New quote</button><button class="button button-primary" data-action="add-invoice">＋ New invoice</button>`;
  return `<button class="button button-secondary" data-action="set-page" data-page="events">View calendar</button><button class="button button-primary" data-action="add-event">＋ New event</button>`;
}

function renderUsersPage() {
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header"><div><div class="panel-title">Normal users</div><div class="panel-subtitle">User accounts can use all event and inventory features.</div></div></div>
    ${state.users.filter((user) => user.role === "user").length
      ? `<div class="table-wrap"><table><thead><tr><th>Username</th><th>Role</th><th>Created</th><th></th></tr></thead><tbody>${state.users.filter((user) => user.role === "user").map((user) => `<tr><td>${escapeHTML(user.username)}</td><td>Normal user</td><td>${new Date(user.created_at).toLocaleDateString()}</td><td><div class="table-actions"><button class="text-button" data-action="edit-user" data-id="${escapeHTML(user.id)}">Edit</button></div></td></tr>`).join("")}</tbody></table></div>`
      : `<div class="empty-state"><strong>No normal users yet</strong>Add a user to give them access to the workspace.</div>`}
  </section>`;
}

function openUserModal(userID = "") {
  const existing = state.users.find((item) => item.id === userID);
  const isEditing = Boolean(existing);
  const body = `<div class="form-grid">
    ${field("Username", "username", "text", true, "3–64 letters, digits, dot, dash or underscore", true, existing?.username || "")}
    ${field(isEditing ? "New password (optional)" : "Password", "password", "password", !isEditing, isEditing ? "Leave blank to keep current password" : "At least 10 characters", true, "", 10, 128)}
  </div>`;
  openModal(isEditing ? "Edit normal user" : "Add normal user", "Passwords are stored as Argon2id hashes.", body, isEditing ? "Save changes" : "Create user", async (event) => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    try {
      await api(isEditing ? `/api/users/${userID}` : "/api/users", {
        method: isEditing ? "PUT" : "POST",
        body: JSON.stringify({ username: data.username, password: data.password })
      });
      closeModal();
      toast(isEditing ? "User updated" : "User created");
      await renderPage();
    } catch (error) { toast(error.message, true); }
  });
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
    } catch (error) { toast(error.message, true); }
  });
}

function initializeWorkspace(user, csrfToken) {
  state.currentUser = user;
  setCSRFToken(csrfToken);
  $("#users-nav").hidden = user.role !== "admin";
  $("#profile-username").textContent = user.username;
  $("#profile-role").textContent = user.role === "admin" ? "Administrator" : "Normal user";
  $("#top-username").textContent = user.username;
}

async function signOut() {
  try {
    await api("/api/auth/logout", { method: "POST" });
  } catch (error) {
    toast(error.message, true);
  }
  window.location.replace("/login.html");
}

async function renderDashboard() {
  const dashboard = await api("/api/dashboard");
  const recent = state.materials.slice(0, 5);
  $("#content").innerHTML = `
    <div class="stat-grid">
      ${statCard("Material types", dashboard.material_count, "In your inventory", "▦", "blue")}
      ${statCard("Available units", dashboard.available_units, "Ready to be booked", "✓", "green")}
      ${statCard("Upcoming events", dashboard.upcoming_events, "Confirmed bookings", "▣", "orange")}
      ${statCard("Open quotes", dashboard.open_quotes, "Waiting for a response", "▤", "purple")}
    </div>
    <div class="dashboard-grid">
      <section class="panel">
        <div class="panel-header"><div><div class="panel-title">Inventory snapshot</div><div class="panel-subtitle">A quick look at your materials</div></div><button class="text-button" data-action="set-page" data-page="materials">View materials →</button></div>
        ${recent.length ? materialTable(recent, false) : emptyState("No materials yet", "Add your first item to start tracking stock.", "Add material", "add-material")}
      </section>
      <section class="panel">
        <div class="panel-header"><div><div class="panel-title">Upcoming events</div><div class="panel-subtitle">What’s coming up next</div></div><button class="text-button" data-action="set-page" data-page="events">View all →</button></div>
        ${eventList(dashboard.recent_events || [])}
      </section>
    </div>
    <section class="panel list-panel">
      <div class="panel-header"><div><div class="panel-title">Recent documents</div><div class="panel-subtitle">Quotes and invoices you’ve created</div></div><button class="text-button" data-action="set-page" data-page="documents">View documents →</button></div>
      ${documentTable(state.documents.slice(0, 4))}
    </section>`;
}

function statCard(label, value, foot, icon, color) {
  return `<div class="stat-card"><div class="stat-top">${label}<span class="stat-icon ${color}">${icon}</span></div><div class="stat-number">${value}</div><div class="stat-foot">${foot}</div></div>`;
}

function materialTable(items, actions = true) {
  const caseBadges = (cases) => (cases && cases.length)
    ? cases.map((c) => `<span class="badge">#${escapeHTML(c.number)}${c.name ? ` · ${escapeHTML(c.name)}` : ""}</span>`).join(" ")
    : `<span class="muted">Single storage</span>`;
  return `<div class="table-wrap"><table><thead><tr><th>Material</th><th>Tag</th><th>Cases</th><th>In stock</th><th>Available now</th><th>Daily rate</th>${actions ? "<th></th>" : ""}</tr></thead><tbody>
    ${items.map((item) => `<tr><td><div class="material-name"><span class="item-thumb">▦</span><span>${escapeHTML(item.name)}<span class="sku-label">${escapeHTML(item.sku)}</span></span></div></td><td>${escapeHTML(item.tag || "Untagged")}</td><td>${caseBadges(item.cases)}</td><td>${item.total_quantity}</td><td><span class="availability"><i class="stock-dot ${item.available_now < Math.max(1, item.total_quantity * .2) ? "low" : ""}"></i>${item.available_now} available</span></td><td>${money(item.daily_rate_cents)}</td>${actions ? `<td><div class="table-actions"><button type="button" class="button button-secondary button-small" aria-label="Edit ${escapeHTML(item.name)}" data-action="edit-material" data-id="${escapeHTML(item.id)}">Edit</button><button type="button" class="delete-button" aria-label="Remove ${escapeHTML(item.name)}" data-action="delete-material" data-id="${escapeHTML(item.id)}">Remove</button></div></td>` : ""}</tr>`).join("")}
    </tbody></table></div>`;
}

function eventList(events) {
  if (!events.length) return emptyState("Nothing on the calendar yet", "Create an event to start a packing list.", "Create event", "add-event");
  return `<div class="event-list">${events.map((event) => {
    const d = monthDay(event.starts_on);
    return `<div class="event-row" data-action="open-packing-list" data-event-id="${escapeHTML(event.id)}" tabindex="0"><div class="event-date"><span>${d.month}</span><strong>${d.day}</strong></div><div class="event-info"><strong>${escapeHTML(event.name)}</strong><span>${escapeHTML(event.customer_name)} · ${escapeHTML(event.location)}</span></div><span class="badge event-status">Confirmed</span></div>`;
  }).join("")}</div>`;
}

function renderMaterials() {
  if (state.materialTab === "tags") return renderTags();
  let rows = state.materials.filter((item) => `${item.name} ${item.sku} ${item.tag}`.toLowerCase().includes(state.filter.toLowerCase()));
  if (state.tagFilter === "__sort__") {
    rows = [...rows].sort((a, b) => (a.tag || "Untagged").localeCompare(b.tag || "Untagged"));
  } else if (state.tagFilter) {
    rows = rows.filter((item) => (item.tag || "Untagged") === state.tagFilter);
  }
  const tagOptions = [
    `<option value="">All tags</option>`,
    `<option value="__sort__"${state.tagFilter === "__sort__" ? " selected" : ""}>Sort by tag (A–Z)</option>`,
    ...state.tags.map((t) => `<option value="${escapeHTML(t.name)}"${state.tagFilter === t.name ? " selected" : ""}>Tag: ${escapeHTML(t.name)}</option>`)
  ].join("");
  $("#content").innerHTML = `${materialTabs()}<section class="panel">
    <div class="panel-header"><div><div class="panel-title">All materials <span class="nav-count">(${state.materials.length})</span></div><div class="panel-subtitle">Stock and availability today</div></div>
      <div class="section-tools"><select class="search-box" data-action="set-tag-filter" aria-label="Filter or sort by tag">${tagOptions}</select><input class="search-box" placeholder="⌕  Search materials..." value="${escapeHTML(state.filter)}" data-action="set-filter"></div>
    </div>${rows.length ? materialTable(rows) : emptyState("No matching materials", "Try another search or add an item.", "Add material", "add-material")}</section>`;
}

function materialTabs() {
  return `<div class="material-tabs" role="tablist" aria-label="Material management">
    <button role="tab" aria-selected="${state.materialTab === "materials"}" class="${state.materialTab === "materials" ? "selected" : ""}" data-action="material-tab" data-tab="materials">Materials <span>${state.materials.length}</span></button>
    <button role="tab" aria-selected="${state.materialTab === "tags"}" class="${state.materialTab === "tags" ? "selected" : ""}" data-action="material-tab" data-tab="tags">Tags <span>${state.tags.length}</span></button>
  </div>`;
}

function setMaterialTab(tab) {
  state.materialTab = tab;
  state.filter = "";
  renderPage();
}

function renderTags() {
  const counts = new Map();
  state.materials.forEach((material) => {
    if (material.tag_id) counts.set(material.tag_id, (counts.get(material.tag_id) || 0) + 1);
  });
  $("#content").innerHTML = `${materialTabs()}<section class="panel">
    <div class="panel-header"><div><div class="panel-title">Material tags</div><div class="panel-subtitle">Organize equipment and group invoice lines</div></div></div>
    ${state.tags.length ? `<div class="table-wrap"><table><thead><tr><th>Tag</th><th>Materials</th><th></th></tr></thead><tbody>${state.tags.map((tag) => `<tr><td>${escapeHTML(tag.name)}</td><td>${counts.get(tag.id) || 0}</td><td><div class="table-actions"><button type="button" class="delete-button" aria-label="Remove ${escapeHTML(tag.name)} tag" data-action="delete-tag" data-id="${escapeHTML(tag.id)}">Remove</button></div></td></tr>`).join("")}</tbody></table></div>` : emptyState("No tags yet", "Add tags such as Lighting or Sound to organize materials.", "Add tag", "add-tag")}
  </section>`;
}

function renderCases() {
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header"><div><div class="panel-title">Cases</div><div class="panel-subtitle">${state.cases.length} case${state.cases.length === 1 ? "" : "s"} · click a case to manage its materials</div></div></div>
    ${state.cases.length ? `<div class="table-wrap"><table><thead><tr><th>Case #</th><th>Name</th><th></th></tr></thead><tbody>${state.cases.map((c) => `<tr style="cursor:pointer" data-action="open-case" data-id="${escapeHTML(c.id)}"><td><strong>#${escapeHTML(c.number)}</strong></td><td>${c.name ? escapeHTML(c.name) : `<span class="muted">Unnamed</span>`}</td><td><div class="table-actions"><button type="button" class="button button-secondary button-small" data-action="edit-case" data-id="${escapeHTML(c.id)}">Rename</button><button type="button" class="delete-button" aria-label="Remove case ${escapeHTML(c.number)}" data-action="delete-case" data-id="${escapeHTML(c.id)}">Remove</button></div></td></tr>`).join("")}</tbody></table></div>` : emptyState("No cases yet", "Create a case to get a randomly generated 6-digit ID.", "New case", "add-case")}
  </section>`;
}

async function renderCaseDetail() {
  const c = state.selectedCase;
  const items = await api(`/api/cases/${c.id}/materials`);
  $("#page-heading").textContent = "";
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">Case #${escapeHTML(c.number)}${c.name ? ` · ${escapeHTML(c.name)}` : ""}</div>
        <div class="panel-subtitle">${items.length} material${items.length === 1 ? "" : "s"} stored in this case</div>
      </div>
      <div class="section-tools">
        <button type="button" class="button button-secondary" data-action="close-case">← Back to cases</button>
      </div>
    </div>
    <div class="case-detail-grid">
      <div class="case-panel-box">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px">
          <strong>Available materials</strong>
        </div>
        <input id="case-material-search" class="search-box" style="width:100%;margin-bottom:10px" placeholder="⌕  Search materials..." value="${escapeHTML(state.caseMaterialSearch)}">
        <div id="case-material-picker" style="max-height:340px;overflow-y:auto;display:flex;flex-direction:column;gap:8px"></div>
        <label style="display:flex;align-items:center;gap:8px;margin-top:12px;font-size:13px;cursor:pointer">
          <input id="case-show-assigned" type="checkbox"${state.caseShowAssigned ? " checked" : ""}>
          <span>Show materials already in another case</span>
        </label>
      </div>
      <div style="border:1px solid var(--border);border-radius:10px;padding:14px">
        <strong style="display:block;margin-bottom:10px">In this case (${items.length})</strong>
        ${items.length ? `<div class="table-wrap"><table><thead><tr><th>Material</th><th>Qty</th><th></th></tr></thead><tbody>${items.map((item) => `<tr style="cursor:pointer${state.selectedCaseMaterialID === item.material_id ? ";background:var(--surface-hover, rgba(0,0,0,0.04))" : ""}" data-action="select-case-material" data-material-id="${escapeHTML(item.material_id)}"><td>${escapeHTML(item.material_name)}</td><td>${item.quantity}</td><td><div class="table-actions"><button type="button" class="delete-button" data-action="remove-case-material" data-line-id="${escapeHTML(item.id)}">Remove</button></div></td></tr>`).join("")}</tbody></table></div>` : `<div style="padding:24px;text-align:center" class="muted">No materials in this case yet.</div>`}
        ${renderSelectedCaseMaterialInfo()}
      </div>
    </div>
  </section>`;

  const renderPicker = () => {
    const query = state.caseMaterialSearch.trim().toLowerCase();
    const list = state.materials.filter((m) => {
      const matches = !query || `${m.name} ${m.sku} ${m.tag || ""}`.toLowerCase().includes(query);
      if (!matches) return false;
      const unassigned = unassignedStock(m);
      const otherCases = (m.cases || []).filter((existing) => existing.id !== c.id);
      if (unassigned <= 0 && otherCases.length === 0) return false;
      if (unassigned <= 0 && !state.caseShowAssigned && !query) return false;
      return true;
    });
    const picker = $("#case-material-picker");
    if (!list.length) {
      picker.innerHTML = `<div class="muted" style="padding:16px;text-align:center">No matching materials.</div>`;
      return;
    }
    picker.innerHTML = list.map((m) => {
      const unassigned = unassignedStock(m);
      const inThisCase = (m.cases || []).find((existing) => existing.id === c.id)?.quantity || 0;
      const maxAdd = Math.max(0, m.total_quantity - inThisCase);
      const otherCases = (m.cases || []).filter((existing) => existing.id !== c.id);
      const badges = otherCases.map((other) => `<span class="badge">In #${escapeHTML(other.number)} (${other.quantity})</span>`).join(" ");
      return `<div class="case-picker-row">
        <div style="min-width:0;flex:1">
          <div style="font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${escapeHTML(m.name)}</div>
          <div style="font-size:12px;display:flex;gap:6px;align-items:center;flex-wrap:wrap"><span class="muted">${escapeHTML(m.sku)} · ${unassigned} in single storage</span>${badges}</div>
        </div>
        <div class="case-picker-controls">
          <input type="number" min="1" max="${maxAdd}" value="${maxAdd > 0 ? 1 : 0}" ${maxAdd <= 0 ? "disabled" : ""} data-qty-for="${escapeHTML(m.id)}" style="width:64px;padding:4px 6px">
          <button type="button" class="button button-primary button-small" ${maxAdd <= 0 ? "disabled" : ""} data-action="quick-add-case-material" data-id="${escapeHTML(m.id)}">Add</button>
        </div>
      </div>`;
    }).join("");
    picker.querySelectorAll("[data-qty-for]").forEach((input) => {
      input.addEventListener("input", () => {
        const max = Number(input.max || 0);
        if (Number(input.value) > max) input.value = max;
        if (Number(input.value) < 1 && max >= 1) input.value = 1;
      });
    });
  };

  renderPicker();
  $("#case-material-search").addEventListener("input", (event) => {
    state.caseMaterialSearch = event.target.value;
    renderPicker();
  });
  $("#case-show-assigned").addEventListener("change", (event) => {
    state.caseShowAssigned = event.target.checked;
    document.cookie = `eventkit_case_show_assigned=${state.caseShowAssigned ? "true" : "false"}; Path=/; Max-Age=31536000; SameSite=Strict`;
    renderPicker();
  });
}

function renderEvents() {
  const events = state.events.filter((event) => `${event.name} ${event.customer_name} ${event.location}`.toLowerCase().includes(state.filter.toLowerCase()));
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header"><div><div class="panel-title">Event schedule</div><div class="panel-subtitle">${state.events.length} event${state.events.length === 1 ? "" : "s"} · select an event to manage its packing list</div></div><div class="section-tools"><input class="search-box" placeholder="⌕  Search events..." value="${escapeHTML(state.filter)}" data-action="set-filter"></div></div>
    ${events.length ? `<div class="event-grid" style="padding:17px">${events.map(eventCard).join("")}</div>` : emptyState("No events yet", "Create an event to reserve materials and build its packing list.", "Create event", "add-event")}</section>`;
}

function eventCard(event) {
  const d = monthDay(event.starts_on);
  return `<article class="event-card" data-action="open-packing-list" data-event-id="${escapeHTML(event.id)}" tabindex="0">
    <div class="event-card-top"><div class="event-date"><span>${d.month}</span><strong>${d.day}</strong></div><div class="event-card-actions"><span class="badge">Confirmed</span><button type="button" class="delete-button" aria-label="Remove ${escapeHTML(event.name)} event" data-action="delete-event" data-id="${escapeHTML(event.id)}">Remove</button></div></div>
    <h3>${escapeHTML(event.name)}</h3><p>${escapeHTML(event.customer_name)}</p>
    <div class="event-card-footer"><span>⌖ ${escapeHTML(event.location)}</span><span>${shortDate(event.starts_on)}${event.ends_on !== event.starts_on ? ` – ${shortDate(event.ends_on)}` : ""}</span></div>
  </article>`;
}

function renderDocuments() {
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header"><div><div class="panel-title">Your documents</div><div class="panel-subtitle">Create quotes and invoices, then download their UBL XML</div></div><div class="section-tools"><input class="search-box" placeholder="⌕  Search documents..." value="${escapeHTML(state.filter)}" data-action="set-filter"></div></div>
    ${documentTable(state.documents.filter((doc) => `${doc.number} ${doc.customer_name} ${doc.kind}`.toLowerCase().includes(state.filter.toLowerCase())))}
  </section>
  <p class="doc-disclaimer"></p>`;
}

function documentTable(documents) {
  if (!documents.length) return emptyState("No documents yet", "Create a quote or invoice for your next event.", "Create a quote", "add-quote");
  return `<div class="table-wrap"><table><thead><tr><th>Document</th><th>Customer</th><th>Issue date</th><th>Due date</th><th>Total</th><th>Status</th><th></th></tr></thead><tbody>${documents.map((doc) => {
    const linkedEvent = state.events.find((event) => event.id === doc.event_id);
    return `<tr><td><span class="doc-number">${escapeHTML(doc.number)}</span></td><td>${escapeHTML(doc.customer_name)}${linkedEvent ? `<span class="sku-label">Event: ${escapeHTML(linkedEvent.name)}</span>` : ""}</td><td>${shortDate(doc.issue_date)}</td><td>${doc.due_date ? shortDate(doc.due_date) : "—"}</td><td>${money(doc.gross_cents, doc.currency)}</td><td><span class="badge ${doc.kind}">${doc.kind === "quote" ? "Open quote" : "Invoice"}</span></td><td><div class="table-actions"><a class="button button-secondary button-small" href="/api/documents/${escapeHTML(doc.id)}/pdf" download>↓ PDF</a><a class="button button-secondary button-small" href="/api/documents/${escapeHTML(doc.id)}/ubl.xml" download>↓ XML</a><button type="button" class="delete-button" aria-label="Remove ${escapeHTML(doc.kind)} ${escapeHTML(doc.number)}" data-action="delete-document" data-id="${escapeHTML(doc.id)}">Remove</button></div></td></tr>`;
  }).join("")}</tbody></table></div>`;
}

async function removeRecord(url, confirmation, successMessage) {
  if (!window.confirm(confirmation)) return;
  try {
    await api(url, { method: "DELETE" });
    toast(successMessage);
    await renderPage();
  } catch (error) {
    toast(error.message, true);
  }
}

function deleteEvent(eventID) {
  const event = state.events.find((item) => item.id === eventID);
  const name = event?.name || "this event";
  return removeRecord(
    `/api/events/${eventID}`,
    `Delete "${name}"? Its packing list will be removed; linked documents will be kept but unlinked.`,
    "Event removed"
  );
}

function deleteMaterial(materialID) {
  const material = state.materials.find((item) => item.id === materialID);
  const name = material?.name || "this material";
  return removeRecord(
    `/api/materials/${materialID}`,
    `Delete "${name}"? Materials used by a packing list cannot be removed.`,
    "Material removed"
  );
}

function deleteTag(tagID) {
  const tag = state.tags.find((item) => item.id === tagID);
  const name = tag?.name || "this tag";
  return removeRecord(
    `/api/tags/${tagID}`,
    `Delete the "${name}" tag? Assigned materials will become untagged.`,
    "Tag removed"
  );
}

function deleteDocument(documentID) {
  const document = state.documents.find((item) => item.id === documentID);
  const label = document ? `${document.kind} ${document.number}` : "this document";
  return removeRecord(
    `/api/documents/${documentID}`,
    `Permanently delete ${label} and its line items? This cannot be undone.`,
    "Document removed"
  );
}

async function openPackingList(eventID) {
  state.selectedEvent = state.events.find((event) => event.id === eventID);
  if (!state.selectedEvent) return;
  await renderPage();
}

async function renderPackingList() {
  const event = state.selectedEvent;
  const [lines, materials] = await Promise.all([
    api(`/api/events/${event.id}/packing-list`), api(`/api/events/${event.id}/availability`)
  ]);
  const materialByID = new Map(state.materials.map((m) => [m.id, m]));
  const caseBadgesFor = (materialID) => {
    const m = materialByID.get(materialID);
    if (!m) return `<span class="muted">Single storage</span>`;
    const cases = (m.cases || []).map((c) => `<button type="button" class="badge case-link" aria-label="Open case #${escapeHTML(c.number)}${c.name ? `, ${escapeHTML(c.name)}` : ""}, ${escapeHTML(c.quantity)} units" data-action="goto-case" data-case-id="${escapeHTML(c.id)}">#${escapeHTML(c.number)}${c.name ? ` · ${escapeHTML(c.name)}` : ""} · (${escapeHTML(c.quantity)})</button>`);
    cases.push(`<span class="muted">${unassignedStock(m)} in single storage</span>`);
    return cases.join(" ");
  };
  $("#page-heading").textContent = "";
  $("#content").innerHTML = `
    <div class="packing-heading"><button class="back-button" data-action="back-to-events">←</button><div><h2>${escapeHTML(event.name)}</h2><p>${escapeHTML(event.customer_name)} · ${escapeHTML(event.location)} · ${shortDate(event.starts_on)} – ${shortDate(event.ends_on)}</p></div><button class="button button-primary" data-action="invoice-from-event" data-event-id="${escapeHTML(event.id)}">Create invoice</button></div>
    <section class="panel"><div class="panel-header"><div><div class="panel-title">Packing list</div><div class="panel-subtitle">Equipment reserved for this event</div></div><span class="badge">${lines.reduce((sum, line) => sum + line.quantity, 0)} units</span></div>
    <div class="case-detail-grid">
      <div class="case-panel-box">
        <strong style="display:block;margin-bottom:10px">Add equipment</strong>
        <input id="event-material-search" class="search-box" style="width:100%;margin-bottom:10px" aria-label="Search materials, SKUs, or cases" placeholder="⌕  Search materials, SKUs, or cases..." value="${escapeHTML(state.eventMaterialSearch)}">
        <div id="event-material-picker" style="max-height:340px;overflow-y:auto;display:flex;flex-direction:column;gap:8px"></div>
      </div>
      <div class="case-panel-box">
        <strong style="display:block;margin-bottom:10px">Reserved (${lines.length})</strong>
        ${lines.length ? `<div class="table-wrap"><table><thead><tr><th>Material</th><th>Cases</th><th>Qty</th><th>Avail.</th><th></th></tr></thead><tbody>${lines.map((line) => `<tr><td>${escapeHTML(line.material_name)}<div class="sku-label">${escapeHTML(line.sku)}</div></td><td>${caseBadgesFor(line.material_id)}</td><td>${line.quantity}</td><td>${line.available}</td><td><div class="table-actions"><button class="text-button" data-action="remove-packing-item" data-event-id="${escapeHTML(event.id)}" data-line-id="${escapeHTML(line.id)}">Remove</button></div></td></tr>`).join("")}</tbody></table></div>` : emptyState("Your packing list is empty", "Add equipment from the left to reserve it for this event.")}
      </div>
    </div></section>`;

  const renderPicker = () => {
    const query = state.eventMaterialSearch.trim().toLowerCase();
    const list = materials.filter((item) => {
      if (item.available_now <= 0) return false;
      const full = materialByID.get(item.id) || item;
      const caseText = (full.cases || []).map((c) => `#${c.number} ${c.name || ""}`).join(" ");
      const matches = !query || `${item.name} ${item.sku} ${full.tag || ""} ${caseText}`.toLowerCase().includes(query);
      return matches;
    });
    const picker = $("#event-material-picker");
    if (!list.length) {
      picker.innerHTML = `<div class="muted" style="padding:16px;text-align:center">No matching available materials.</div>`;
      return;
    }
    picker.innerHTML = list.map((item) => `<div class="case-picker-row">
      <div style="min-width:0;flex:1">
        <div style="font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${escapeHTML(item.name)}</div>
        <div style="font-size:12px;display:flex;gap:6px;align-items:center;flex-wrap:wrap"><span class="muted">${escapeHTML(item.sku)} · ${item.available_now} available</span></div>
      </div>
      <div class="case-picker-controls">
        <input type="number" min="1" max="${item.available_now}" value="1" data-event-qty-for="${escapeHTML(item.id)}" style="width:64px;padding:4px 6px">
        <button type="button" class="button button-primary button-small" data-action="quick-add-packing-item" data-event-id="${escapeHTML(event.id)}" data-id="${escapeHTML(item.id)}">Add</button>
      </div>
    </div>`).join("");
  };

  renderPicker();
  $("#event-material-search").addEventListener("input", (e) => {
    state.eventMaterialSearch = e.target.value;
    renderPicker();
  });
}

async function addPackingItem(event, eventID) {
  event.preventDefault();
  const form = new FormData(event.target);
  try {
    await api(`/api/events/${eventID}/packing-list`, { method: "POST", body: JSON.stringify({ material_id: form.get("material_id"), quantity: Number(form.get("quantity")) }) });
    toast("Equipment added to packing list");
    await loadCommon();
    await renderPackingList();
  } catch (error) { toast(error.message, true); }
}

async function removePackingItem(eventID, lineID) {
  try {
    await api(`/api/events/${eventID}/packing-list/${lineID}`, { method: "DELETE" });
    toast("Item removed");
    await renderPage();
  } catch (error) { toast(error.message, true); }
}

async function openInvoiceFromEvent(eventID) {
  const event = state.events.find((item) => item.id === eventID);
  if (!event) return toast("Event not found", true);
  try {
    const packingLines = await api(`/api/events/${eventID}/packing-list`);
    if (!packingLines.length) {
      toast("Add equipment to the packing list before creating an invoice", true);
      return;
    }
    const days = Math.max(1, Math.floor(
      (Date.parse(`${event.ends_on}T00:00:00Z`) - Date.parse(`${event.starts_on}T00:00:00Z`)) / 86400000
    ) + 1);
    const materialByID = new Map(state.materials.map((material) => [material.id, material]));
    const lines = packingLines.map((line) => ({
      description: `${line.material_name} · ${line.quantity} ${line.quantity === 1 ? "unit" : "units"} × ${days} ${days === 1 ? "day" : "days"}`,
      quantity: line.quantity,
      unit_cents: (materialByID.get(line.material_id)?.daily_rate_cents || 0) * days,
      tag: line.tag || "",
      tax_rate_bps: 1900
    }));
    openDocumentModal("invoice", { event, lines });
  } catch (error) {
    toast(error.message, true);
  }
}

function setFilter(value) {
  state.filter = value;
  const input = document.activeElement;
  const position = input?.selectionStart;
  renderPage().then(() => {
    const next = $('[data-action="set-filter"]');
    if (next) { next.focus(); next.setSelectionRange(position, position); }
  });
}

function emptyState(title, message, action, actionName) {
  return `<div class="empty-state"><strong>${escapeHTML(title)}</strong>${escapeHTML(message)}${action ? `<br><br><button class="button button-secondary button-small" data-action="${escapeHTML(actionName)}">＋ ${escapeHTML(action)}</button>` : ""}</div>`;
}

function openModal(title, subtitle, body, submitLabel, onSubmit) {
  $("#modal-root").innerHTML = `<div class="modal-backdrop" data-action="close-modal-backdrop"><section class="modal" role="dialog" aria-modal="true" aria-labelledby="modal-title">
    <header class="modal-header"><div><h2 id="modal-title">${escapeHTML(title)}</h2><p>${escapeHTML(subtitle)}</p></div><button type="button" class="modal-close" data-action="close-modal" aria-label="Close">×</button></header>
    <form id="modal-form"><div class="modal-body">${body}</div><footer class="modal-footer"><button type="button" class="button button-secondary" data-action="close-modal">Cancel</button><button class="button button-primary">${escapeHTML(submitLabel)}</button></footer></form></section></div>`;
  $("#modal-form").addEventListener("submit", onSubmit);
  $(".modal-backdrop").addEventListener("keydown", (event) => { if (event.key === "Escape") closeModal(); });
  $(".modal-backdrop").tabIndex = -1;
  $(".modal-backdrop").focus();
}

function closeModal() { $("#modal-root").textContent = ""; }
function field(label, name, type = "text", required = true, placeholder = "", full = false, value = "", minLength, maxLength) {
  const lengthAttributes = `${minLength ? ` minlength="${minLength}"` : ""}${maxLength ? ` maxlength="${maxLength}"` : ""}`;
  return `<div class="field${full ? " full" : ""}"><label for="${escapeHTML(name)}">${escapeHTML(label)}</label><input id="${escapeHTML(name)}" name="${escapeHTML(name)}" class="form-control" type="${escapeHTML(type)}" ${required ? "required" : ""}${lengthAttributes} placeholder="${escapeHTML(placeholder)}" value="${escapeHTML(value)}"></div>`;
}

function editMaterial(materialID) {
  const material = state.materials.find((item) => item.id === materialID);
  if (material) openMaterialModal(material);
}

function openMaterialModal(material = null) {
  const isEdit = Boolean(material);
  const dailyRateValue = isEdit ? String((material.daily_rate_cents || 0) / 100) : "0";
  openModal(
    isEdit ? "Edit material" : "Add a material",
    isEdit ? "Update item details in your rental inventory." : "Add a new item to your rental inventory.",
    `<div class="form-grid">
    ${field("Material name", "name", "text", true, "e.g. LED par light", true, isEdit ? material.name : "")}
    ${field("SKU", "sku", "text", true, "e.g. LGT-014", false, isEdit ? material.sku : "")}
    <div class="field"><label for="tag_id">Tag</label><select id="tag_id" name="tag_id" class="form-control"><option value="">No tag</option>${state.tags.map((tag) => `<option value="${escapeHTML(tag.id)}"${isEdit && tag.id === material.tag_id ? " selected" : ""}>${escapeHTML(tag.name)}</option>`).join("")}</select></div>
    ${field("Total quantity", "total_quantity", "number", true, "", false, isEdit ? String(material.total_quantity) : "1")}
    ${field("Daily rate (€)", "daily_rate", "number", false, "", false, dailyRateValue)}
  </div>`,
    isEdit ? "Save changes" : "Add material",
    async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(event.currentTarget));
      try {
        await api(isEdit ? `/api/materials/${material.id}` : "/api/materials", {
          method: isEdit ? "PUT" : "POST",
          body: JSON.stringify({
            name: data.name,
            sku: data.sku,
            tag_id: data.tag_id,
            total_quantity: Number(data.total_quantity),
            daily_rate_cents: Math.round(Number(data.daily_rate || 0) * 100)
          })
        });
        closeModal();
        toast(isEdit ? "Material updated" : "Material added");
        await renderPage();
      } catch (error) { toast(error.message, true); }
    }
  );
}

function openEventModal() {
  const today = new Date().toISOString().slice(0, 10);
  openModal("Create an event", "Set the dates and details to begin planning.", `<div class="form-grid">
    ${field("Event name", "name", "text", true, "e.g. Summer Sound Festival", true)}
    ${field("Customer / organiser", "customer_name", "text", true, "Customer name")}
    ${field("Location / venue", "location", "text", true, "Venue or address", true)}
    ${field("Start date", "starts_on", "date", true, "", false, today)}
    ${field("End date", "ends_on", "date", true, "", false, today)}
  </div>`, "Create event", async (event) => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    try {
      await api("/api/events", { method: "POST", body: JSON.stringify(data) });
      closeModal(); toast("Event created"); await renderPage();
    } catch (error) { toast(error.message, true); }
  });
}

function addDocumentLine(line = {}) {
  const container = $("#document-lines");
  const row = document.createElement("div");
  row.className = "line-editor";
  row.innerHTML = `<div class="line-editor-head"><span>Line item</span><button type="button" class="remove-line" data-action="remove-line">Remove</button></div>
    <div class="line-editor-grid"><input class="form-control line-description" placeholder="Description" value="${escapeHTML(line.description || "")}" required><input class="form-control line-quantity" type="number" min="1" value="${Number(line.quantity) || 1}" title="Quantity" required><input class="form-control line-price" type="number" min="0" step="0.01" value="${((Number(line.unit_cents) || 0) / 100).toFixed(2)}" title="Unit price" required><input class="form-control line-tax" type="number" min="0" max="100" step="0.01" value="${Number.isFinite(line.tax_rate_bps) ? line.tax_rate_bps / 100 : 19}" title="VAT %" required><select class="form-control line-tag" title="Tag"><option value="">No tag</option>${state.tags.map((tag) => `<option value="${escapeHTML(tag.name)}" ${tag.name === line.tag ? "selected" : ""}>${escapeHTML(tag.name)}</option>`).join("")}</select></div>`;
  container.append(row);
}

function openDocumentModal(kind, options = {}) {
  const event = options.event;
  const body = `${event ? `<input type="hidden" name="event_id" value="${escapeHTML(event.id)}"><p class="event-invoice-note">Invoice linked to <strong>${escapeHTML(event.name)}</strong>. Add the customer's billing address before saving.</p>` : ""}
  <div class="form-grid">
    ${field("Customer / company", "customer_name", "text", true, "", false, event?.customer_name || "")}
    <div class="field"><label for="customer_email">Email</label><input id="customer_email" name="customer_email" class="form-control" type="email"></div>
    ${field("Street and number", "street", "text", true, "Customer address", true)}
    ${field("Postal code", "postal_code", "text", true)}
    ${field("City", "city", "text", true)}
    ${field("Country code", "country_code", "text", true, "DE", false, "DE")}
    ${field("Currency", "currency", "text", true, "EUR", false, "EUR")}
    ${field("Due date", "due_date", "date", false)}
  </div><div class="line-editor-head" style="margin-top:19px"><strong>Items</strong><button type="button" class="text-button" data-action="add-document-line">＋ Add line</button></div><div id="document-lines"></div>`;
  openModal(event ? `New ${kind} for ${event.name}` : `New ${kind}`, "Add customer details and at least one line item.", body, `Create ${kind}`, async (event) => {
    event.preventDefault();
    const form = event.currentTarget;
    const data = Object.fromEntries(new FormData(form));
    const lines = [...$("#document-lines").querySelectorAll(".line-editor")].map((row) => ({
      description: row.querySelector(".line-description").value,
      tag: row.querySelector(".line-tag").value,
      quantity: Number(row.querySelector(".line-quantity").value),
      unit_cents: Math.round(Number(row.querySelector(".line-price").value) * 100),
      tax_rate_bps: Math.round(Number(row.querySelector(".line-tax").value) * 100)
    }));
    try {
      await api("/api/documents", { method: "POST", body: JSON.stringify({ kind, event_id: data.event_id || "", customer_name: data.customer_name, customer_email: data.customer_email, street: data.street, postal_code: data.postal_code, city: data.city, country_code: data.country_code, currency: data.currency, due_date: data.due_date, lines }) });
      closeModal(); toast(`${kind === "quote" ? "Quote" : "Invoice"} created`); await renderPage();
    } catch (error) { toast(error.message, true); }
  });
  if (options.lines?.length) options.lines.forEach(addDocumentLine);
  else addDocumentLine();
}

document.addEventListener("click", (event) => {
  const pageLink = event.target.closest("[data-page]");
  if (pageLink) {
    if (pageLink instanceof HTMLAnchorElement) event.preventDefault();
    setPage(pageLink.dataset.page);
    return;
  }

  const target = event.target.closest("[data-action]");
  if (!target) return;
  const id = target.dataset.id;
  switch (target.dataset.action) {
    case "mark-notifications-read": markNotificationsRead(); break;
    case "open-notification": openNotification(id); break;
    case "retry": renderPage(); break;
    case "add-user": openUserModal(); break;
    case "edit-user": openUserModal(id); break;
    case "add-tag": openTagModal(); break;
    case "add-case": openCaseModal(); break;
    case "open-case": state.selectedCase = state.cases.find((c) => c.id === id) || null; renderPage(); break;
    case "close-case": state.selectedCase = null; renderPage(); break;
    case "add-case-material": openAddCaseMaterialModal(); break;
    case "quick-add-case-material": quickAddCaseMaterial(id); break;
    case "quick-add-packing-item": quickAddPackingItem(event.target.closest("[data-event-id]")?.dataset.eventId, id); break;
    case "goto-case": {
      const targetCase = state.cases.find((c) => c.id === event.target.closest("[data-case-id]")?.dataset.caseId);
      if (targetCase) {
        state.selectedEvent = null;
        state.selectedCase = targetCase;
        state.page = "cases";
        document.querySelectorAll(".nav-link").forEach((n) => n.classList.toggle("active", n.dataset.page === "cases"));
        renderPage();
      }
      break;
    }
    case "select-case-material": state.selectedCaseMaterialID = event.target.closest("[data-material-id]")?.dataset.materialId || null; renderPage(); break;
    case "remove-case-material": removeCaseMaterial(event.target.closest("[data-line-id]")?.dataset.lineId); break;
    case "edit-case": openCaseModal(state.cases.find((c) => c.id === id)); break;
    case "add-material": openMaterialModal(); break;
    case "edit-material": editMaterial(id); break;
    case "add-event": openEventModal(); break;
    case "add-quote": openDocumentModal("quote"); break;
    case "add-invoice": openDocumentModal("invoice"); break;
    case "set-page": setPage(target.dataset.page); break;
    case "material-tab": setMaterialTab(target.dataset.tab); break;
    case "delete-material": deleteMaterial(id); break;
    case "delete-tag": deleteTag(id); break;
    case "delete-case": deleteCase(id); break;
    case "delete-event": deleteEvent(id); break;
    case "delete-document": deleteDocument(id); break;
    case "open-packing-list": openPackingList(target.dataset.eventId); break;
    case "invoice-from-event": openInvoiceFromEvent(target.dataset.eventId); break;
    case "back-to-events": state.selectedEvent = null; renderPage(); break;
    case "remove-packing-item": removePackingItem(target.dataset.eventId, target.dataset.lineId); break;
    case "close-modal-backdrop":
      if (event.target === target) closeModal();
      break;
    case "close-modal": closeModal(); break;
    case "remove-line": target.closest(".line-editor").remove(); break;
    case "add-document-line": addDocumentLine(); break;
  }
});
document.addEventListener("input", (event) => {
  if (event.target.matches('[data-action="set-filter"]')) setFilter(event.target.value);
  if (event.target.matches('[data-action="set-tag-filter"]')) { state.tagFilter = event.target.value; renderPage(); }
});
document.addEventListener("submit", (event) => {
  const form = event.target.closest('[data-action="add-packing-item"]');
  if (form) addPackingItem(event, form.dataset.eventId);
});
$("#notification-button").addEventListener("click", toggleNotifications);
document.addEventListener("click", (event) => {
  if (!event.target.closest(".notification-anchor") && !$("#notification-panel").hidden) {
    $("#notification-panel").hidden = true;
    $("#notification-button").setAttribute("aria-expanded", "false");
  }
});
document.addEventListener("keydown", (event) => {
  const packingTarget = event.target.matches?.('[data-action="open-packing-list"]') ? event.target : null;
  if (packingTarget && (event.key === "Enter" || event.key === " ")) {
    event.preventDefault();
    openPackingList(packingTarget.dataset.eventId);
  }
  if (event.key === "Escape" && !$("#notification-panel").hidden) {
    $("#notification-panel").hidden = true;
    $("#notification-button").setAttribute("aria-expanded", "false");
    $("#notification-button").focus();
  }
});
$("#today-label").textContent = new Date().toLocaleDateString(undefined, { weekday: "short", day: "numeric", month: "short", year: "numeric" });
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
$("#account-menu-button").addEventListener("click", toggleAccountMenu);
$("#account-menu").addEventListener("click", (event) => {
  if (event.target.closest(".account-menu-item")) {
    closeAccountMenu();
    closeMobileNavigation();
  }
});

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

mobileNavigationToggle.addEventListener("click", toggleMobileNavigation);
$("#mobile-nav-close").addEventListener("click", () => closeMobileNavigation(true));
mobileNavigationBackdrop.addEventListener("click", () => closeMobileNavigation(true));
window.addEventListener("resize", syncMobileNavigation);
syncMobileNavigation();

document.addEventListener("click", (event) => {
  if (!event.target.closest(".notification-anchor") && !$("#notification-panel").hidden) {
    $("#notification-panel").hidden = true;
    $("#notification-button").setAttribute("aria-expanded", "false");
  }
  if (!event.target.closest(".account-anchor")) {
    closeAccountMenu();
  }
});

document.addEventListener("keydown", (event) => {
  const packingTarget = event.target.matches?.('[data-action="open-packing-list"]') ? event.target : null;
  if (packingTarget && (event.key === "Enter" || event.key === " ")) {
    event.preventDefault();
    openPackingList(packingTarget.dataset.eventId);
  }
  if (event.key === "Escape") {
    if (mobileNavigation.classList.contains("is-open")) {
      closeMobileNavigation(true);
    }
    if (!$("#notification-panel").hidden) {
      $("#notification-panel").hidden = true;
      $("#notification-button").setAttribute("aria-expanded", "false");
      $("#notification-button").focus();
    }
    closeAccountMenu(true);
  }
});

function openCaseModal(existing) {
  openModal(
    existing ? `Rename case ${existing.number}` : "New case",
    existing ? "Update the optional name for this case." : "A unique 6-digit case number will be generated automatically.",
    `<div class="form-grid">${field("Name (optional)", "name", "text", false, "e.g. FOH Rack, Cable Box A", true, existing ? existing.name : "")}</div>`,
    existing ? "Save" : "Generate case",
    async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(event.currentTarget));
      try {
        if (existing) {
          await api(`/api/cases/${existing.id}`, { method: "PUT", body: JSON.stringify({ name: data.name }) });
          toast("Case updated");
        } else {
          await api("/api/cases", { method: "POST", body: JSON.stringify({ name: data.name }) });
          toast("Case created");
        }
        closeModal();
        await loadCommon();
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );
}

async function deleteCase(id) {
  await api(`/api/cases/${id}`, { method: "DELETE" });
  await loadCommon();
  await renderPage();
}

async function removeCaseMaterial(lineID) {
  if (!state.selectedCase || !lineID) return;
  try {
    await api(`/api/cases/${state.selectedCase.id}/materials/${lineID}`, { method: "DELETE" });
    toast("Material removed from case");
    await loadCommon();
    await renderPage();
  } catch (error) {
    toast(error.message, true);
  }
}

function openAddCaseMaterialModal() {
  const c = state.selectedCase;
  if (!c) return;
  const options = state.materials.map((m) => {
    const loc = (m.cases && m.cases.length) ? `Case #${m.cases[0].number}` : "Single storage";
    return `<option value="${escapeHTML(m.id)}">${escapeHTML(m.name)} (${escapeHTML(m.sku)}) — ${escapeHTML(loc)}</option>`;
  }).join("");
  openModal(
    `Add material to Case #${c.number}`,
    "Select a material from single storage or another case.",
    `<div class="form-grid">
      <div class="field full"><label>Material<select name="material_id" required>${options}</select></label></div>
      ${field("Quantity", "quantity", "number", true, "1", false, "1")}
    </div>`,
    "Add to case",
    async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(event.currentTarget));
      const material = state.materials.find((m) => m.id === data.material_id);
      const quantity = Number(data.quantity);
      const otherCase = material?.cases?.find((existing) => existing.id !== c.id);
      if (otherCase) {
        openMoveCaseMaterialModal(material, otherCase, quantity);
        return;
      }
      try {
        await api(`/api/cases/${c.id}/materials`, { method: "POST", body: JSON.stringify({ material_id: data.material_id, quantity, move: false }) });
        toast("Material added to case");
        closeModal();
        await loadCommon();
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );
}

function openMoveCaseMaterialModal(material, fromCase, quantity) {
  const target = state.selectedCase;
  const fromLabel = `#${fromCase.number}${fromCase.name ? ` (${fromCase.name})` : ""}`;
  const toLabel = `#${target.number}${target.name ? ` (${target.name})` : ""}`;
  openModal(
    "Move material?",
    `${material.name} is currently in Case ${fromLabel}.`,
    `<p style="margin:0">Do you want to move <strong>${escapeHTML(material.name)}</strong> from Case ${escapeHTML(fromLabel)} to Case ${escapeHTML(toLabel)}?</p>`,
    "Move to this case",
    async (event) => {
      event.preventDefault();
      try {
        await api(`/api/cases/${target.id}/materials`, { method: "POST", body: JSON.stringify({ material_id: material.id, quantity, move: true }) });
        toast(`Moved ${material.name} to Case #${target.number}`);
        closeModal();
        await loadCommon();
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );
}

function unassignedStock(material) {
  const inCases = (material.cases || []).reduce((sum, c) => sum + (c.quantity || 0), 0);
  return Math.max(0, material.total_quantity - inCases);
}

function renderSelectedCaseMaterialInfo() {
  if (!state.selectedCaseMaterialID) return "";
  const m = state.materials.find((item) => item.id === state.selectedCaseMaterialID);
  if (!m) return "";
  return `<div style="margin-top:14px;padding:12px;border:1px solid var(--border);border-radius:8px;background:var(--surface-subtle, rgba(0,0,0,0.02))">
    <div style="font-weight:600;margin-bottom:4px">${escapeHTML(m.name)}</div>
    <div class="case-material-info-grid">
      <span><span class="muted">SKU:</span> ${escapeHTML(m.sku)}</span>
      <span><span class="muted">Tag:</span> ${escapeHTML(m.tag || "Untagged")}</span>
      <span><span class="muted">Available now:</span> ${m.available_now} / ${m.total_quantity}</span>
      <span><span class="muted">Single storage:</span> ${unassignedStock(m)}</span>
      <span><span class="muted">Daily rate:</span> ${money(m.daily_rate_cents)}</span>
    </div>
  </div>`;
}

async function quickAddCaseMaterial(materialID) {
  const c = state.selectedCase;
  if (!c || !materialID) return;
  const material = state.materials.find((m) => m.id === materialID);
  if (!material) return;
  const qtyInput = $(`[data-qty-for="${materialID}"]`);
  const quantity = Math.max(1, Number(qtyInput?.value || 1));
  const unassigned = unassignedStock(material);
  if (quantity <= unassigned) {
    try {
      await api(`/api/cases/${c.id}/materials`, { method: "POST", body: JSON.stringify({ material_id: materialID, quantity, transfers: [] }) });
      toast("Material added to case");
      await loadCommon();
      await renderPage();
    } catch (error) {
      toast(error.message, true);
    }
    return;
  }
  const needed = quantity - unassigned;
  const otherCases = (material.cases || []).filter((existing) => existing.id !== c.id && existing.quantity > 0);
  const maxTransferable = otherCases.reduce((sum, existing) => sum + existing.quantity, 0);
  if (needed > maxTransferable) {
    toast(`Only ${unassigned + maxTransferable} units available to add or transfer.`, true);
    return;
  }
  openTransferCaseMaterialModal(material, quantity, unassigned, needed, otherCases);
}

function openTransferCaseMaterialModal(material, totalQuantity, unassigned, needed, otherCases) {
  const target = state.selectedCase;
  const rows = otherCases.map((src) => `
    <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;padding:8px 0;border-bottom:1px solid var(--border)">
      <div>
        <strong>Case #${escapeHTML(src.number)}</strong>${src.name ? ` · ${escapeHTML(src.name)}` : ""}
        <div class="muted" style="font-size:12px">${src.quantity} available in this case</div>
      </div>
      <input type="number" min="0" max="${Math.min(src.quantity, needed)}" value="0" data-transfer-case="${escapeHTML(src.id)}" data-case-avail="${src.quantity}" style="width:76px;padding:4px 6px">
    </div>
  `).join("");
  openModal(
    `Transfer ${material.name}`,
    `Not enough in single storage (${unassigned} available, ${totalQuantity} requested).`,
    `<div>
      <p style="margin-top:0"><strong>${unassigned}</strong> will be taken from single storage. Select <strong>${needed}</strong> more from other case(s) to transfer to Case #${escapeHTML(target.number)}:</p>
      ${rows}
      <div id="transfer-remaining" class="muted" style="margin-top:10px;font-size:13px">Remaining to select: ${needed}</div>
    </div>`,
    "Transfer & add",
    async (event) => {
      event.preventDefault();
      const transfers = [];
      let sum = 0;
      event.currentTarget.querySelectorAll("[data-transfer-case]").forEach((input) => {
        const qty = Number(input.value || 0);
        if (qty > 0) {
          transfers.push({ case_id: input.dataset.transferCase, quantity: qty });
          sum += qty;
        }
      });
      if (sum !== needed) {
        toast(`Please select exactly ${needed} unit(s) to transfer (currently ${sum}).`, true);
        return;
      }
      try {
        await api(`/api/cases/${target.id}/materials`, { method: "POST", body: JSON.stringify({ material_id: material.id, quantity: totalQuantity, transfers }) });
        toast(`Added ${totalQuantity} × ${material.name} to Case #${target.number}`);
        closeModal();
        await loadCommon();
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );
  const transferInputs = [...document.querySelectorAll("#modal-form [data-transfer-case]")];
  const syncTransferLimits = (changed) => {
    const othersSum = transferInputs.reduce((acc, el) => el === changed ? acc : acc + Math.max(0, Number(el.value || 0)), 0);
    if (changed) {
      const avail = Number(changed.dataset.caseAvail || 0);
      const cap = Math.max(0, Math.min(avail, needed - othersSum));
      if (Number(changed.value || 0) > cap) changed.value = cap;
      if (Number(changed.value || 0) < 0) changed.value = 0;
    }
    const totalSelected = transferInputs.reduce((acc, el) => acc + Math.max(0, Number(el.value || 0)), 0);
    transferInputs.forEach((el) => {
      const avail = Number(el.dataset.caseAvail || 0);
      const selfVal = Math.max(0, Number(el.value || 0));
      el.max = Math.max(0, Math.min(avail, needed - (totalSelected - selfVal)));
    });
    const rem = $("#transfer-remaining");
    if (rem) rem.textContent = `Remaining to select: ${Math.max(0, needed - totalSelected)}`;
  };
  transferInputs.forEach((el) => el.addEventListener("input", () => syncTransferLimits(el)));
}

async function quickAddPackingItem(eventID, materialID) {
  if (!eventID || !materialID) return;
  const qtyInput = $(`[data-event-qty-for="${materialID}"]`);
  const quantity = Math.max(1, Number(qtyInput?.value || 1));
  try {
    await api(`/api/events/${eventID}/packing-list`, { method: "POST", body: JSON.stringify({ material_id: materialID, quantity }) });
    toast("Equipment added to packing list");
    await loadCommon();
    await renderPackingList();
  } catch (error) {
    toast(error.message, true);
  }
}
