function renderStaffPage() {
  const query = (state.filter || "").toLowerCase();
  const rows = (state.staff || []).filter((member) =>
    `${member.first_name} ${member.last_name} ${member.role} ${member.email} ${member.phone} ${member.username || ""}`.toLowerCase().includes(query)
  );
  const fullName = (m) => [m.first_name, m.last_name].filter(Boolean).join(" ").trim() || m.username || "—";

  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">Staff <span class="nav-count">(${(state.staff || []).length})</span></div>
        <div class="panel-subtitle">Manage internal users and external staff without an account</div>
      </div>
      <div class="section-tools">
        <input class="search-box" placeholder="⌕  Search staff..." value="${escapeHTML(state.filter)}" data-action="set-filter">
      </div>
    </div>
    ${rows.length
      ? `<div class="table-wrap"><table><thead><tr><th>Name</th><th>Account</th><th>Role / Position</th><th>Hourly rate</th><th>Email</th><th>Phone</th><th></th></tr></thead><tbody>
        ${rows.map((m) => `<tr>
          <td><strong>${escapeHTML(fullName(m))}</strong></td>
          <td>${m.username ? `<span class="badge">${escapeHTML(m.username)}</span>` : `<span class="muted">No account</span>`}</td>
          <td>${escapeHTML(m.role || "—")}</td>
          <td>${money(m.hourly_rate_cents || 0)} / h</td>
          <td>${escapeHTML(m.email || "—")}</td>
          <td>${escapeHTML(m.phone || "—")}</td>
          <td><div class="table-actions">
            <button type="button" class="button button-secondary button-small" data-action="edit-staff" data-id="${escapeHTML(m.id)}">Edit</button>
            <button type="button" class="delete-button" data-action="delete-staff" data-id="${escapeHTML(m.id)}">Remove</button>
          </div></td>
        </tr>`).join("")}
      </tbody></table></div>`
      : emptyState("No staff members yet", "Add team members with or without a user account.", "Add staff", "add-staff")}
  </section>`;
}

async function openStaffModal(staffID = "") {
  const existing = (state.staff || []).find((item) => item.id === staffID);
  const isEdit = Boolean(existing);

  if (state.currentUser?.role === "admin" && (!state.users || !state.users.length)) {
    try {
      state.users = await api("/api/users");
    } catch {
      state.users = [];
    }
  }

  const userOptions = state.currentUser?.role === "admin"
    ? [
        `<option value="">No linked account (external staff)</option>`,
        ...(state.users || []).map((u) => {
          const name = [u.first_name, u.last_name].filter(Boolean).join(" ").trim();
          const label = name ? `${name} (${u.username})` : u.username;
          return `<option value="${escapeHTML(u.id)}" data-first="${escapeHTML(u.first_name || "")}" data-last="${escapeHTML(u.last_name || "")}"${isEdit && existing.user_id === u.id ? " selected" : ""}>${escapeHTML(label)}</option>`;
        })
      ].join("")
    : "";

  if (!state.settings) {
    try {
      state.settings = await api("/api/settings");
    } catch {
      // ignore if non-admin or not configured
    }
  }
  const defaultRate = (state.settings?.billing?.default_staff_hourly_rate_cents || 0) / 100;
  const hourlyRateValue = isEdit ? String((existing.hourly_rate_cents || 0) / 100) : String(defaultRate);

  const body = `<div class="form-grid">
    ${state.currentUser?.role === "admin" ? `<div class="field field-full"><label for="staff-user-id">Linked user account (optional)</label><select id="staff-user-id" name="user_id" class="form-control">${userOptions}</select></div>` : `<input type="hidden" name="user_id" value="${escapeHTML(existing?.user_id || "")}">`}
    ${field("First name", "first_name", "text", false, "e.g. Max", false, existing?.first_name || "")}
    ${field("Last name", "last_name", "text", false, "e.g. Mustermann", false, existing?.last_name || "")}
    ${field("Role / Position", "role", "text", false, "e.g. Sound engineer", true, existing?.role || "")}
    ${field("Hourly rate (€ / h)", "hourly_rate", "number", false, "0", false, hourlyRateValue)}
    ${field("Email", "email", "email", false, "staff@example.com", false, existing?.email || "")}
    ${field("Phone", "phone", "tel", false, "+49 170 0000000", false, existing?.phone || "")}
    <label class="field field-full"><span>Notes</span><textarea name="notes" class="form-control" rows="2" placeholder="Optional notes">${escapeHTML(existing?.notes || "")}</textarea></label>
  </div>`;

  openModal(
    isEdit ? "Edit staff member" : "Add staff member",
    "You can link an existing user account or add external staff without an account.",
    body,
    isEdit ? "Save changes" : "Add staff",
    async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(event.currentTarget));
      const payload = {
        user_id: (data.user_id || "").trim(),
        first_name: (data.first_name || "").trim(),
        last_name: (data.last_name || "").trim(),
        role: (data.role || "").trim(),
        email: (data.email || "").trim(),
        phone: (data.phone || "").trim(),
        notes: (data.notes || "").trim(),
        hourly_rate_cents: Math.round((Number(data.hourly_rate || 0) || 0) * 100)
      };
      try {
        await api(isEdit ? `/api/staff/${encodeURIComponent(staffID)}` : "/api/staff", {
          method: isEdit ? "PUT" : "POST",
          body: JSON.stringify(payload)
        });
        closeModal();
        toast(isEdit ? "Staff member updated" : "Staff member added");
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );

  const userSelect = $("#staff-user-id");
  if (userSelect) {
    userSelect.addEventListener("change", () => {
      const opt = userSelect.selectedOptions?.[0];
      if (!opt || !opt.value) return;
      const firstInput = document.querySelector('[name="first_name"]');
      const lastInput = document.querySelector('[name="last_name"]');
      if (firstInput && !firstInput.value.trim()) firstInput.value = opt.dataset.first || "";
      if (lastInput && !lastInput.value.trim()) lastInput.value = opt.dataset.last || "";
    });
  }
}

function deleteStaffMember(staffID) {
  const member = (state.staff || []).find((item) => item.id === staffID);
  const name = member ? ([member.first_name, member.last_name].filter(Boolean).join(" ").trim() || member.username || "this staff member") : "this staff member";
  confirmDeleteModal(
    "Remove staff member",
    `Remove "${name}" from staff?`,
    `/api/staff/${encodeURIComponent(staffID)}`,
    "Staff member removed"
  );
}
