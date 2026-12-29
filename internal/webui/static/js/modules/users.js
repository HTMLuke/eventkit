function renderUsersPage() {
  const securityStatus = (user) => {
    if (user.must_change_password) return "Password change required";
    if (!user.totp_enabled && !user.passkey_enabled) return "MFA setup required";
    if (user.totp_enabled && user.passkey_enabled) return "TOTP and passkey";
    return user.totp_enabled ? "TOTP enabled" : "Passkey enabled";
  };
  const fullName = (user) => [user.first_name, user.last_name].filter(Boolean).join(" ").trim() || "—";
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header"><div><div class="panel-title">Users and access</div><div class="panel-subtitle">Administrators manage accounts and workspace settings. Both roles can use event and inventory features.</div></div></div>
    ${state.users.length
      ? `<div class="table-wrap"><table><thead><tr><th>Name</th><th>Username</th><th>Role</th><th>Security setup</th><th>Created</th><th></th></tr></thead><tbody>${state.users.map((user) => `<tr><td>${escapeHTML(fullName(user))}</td><td>${escapeHTML(user.username)}</td><td>${user.role === "admin" ? "Administrator" : "Normal user"}</td><td>${escapeHTML(securityStatus(user))}</td><td>${new Date(user.created_at).toLocaleDateString()}</td><td><div class="table-actions"><button class="text-button" data-action="edit-user" data-id="${escapeHTML(user.id)}">Edit</button></div></td></tr>`).join("")}</tbody></table></div>`
      : `<div class="empty-state"><strong>No users yet</strong>Add a user to give them access to the workspace.</div>`}
  </section>`;
}

function openUserModal(userID = "") {
  const existing = state.users.find((item) => item.id === userID);
  const isEditing = Boolean(existing);
  const adminCount = state.users.filter((item) => item.role === "admin").length;
  const isLastAdmin = isEditing && existing.role === "admin" && adminCount <= 1;
  const body = `<div class="form-grid">
    ${field("First name", "first_name", "text", false, "e.g. Max", false, existing?.first_name || "")}
    ${field("Last name", "last_name", "text", false, "e.g. Mustermann", false, existing?.last_name || "")}
    ${field("Username", "username", "text", true, "3–64 letters, digits, dot, dash or underscore", true, existing?.username || "")}
    ${field(isEditing ? "New password (optional)" : "Password", "password", "password", !isEditing, isEditing ? "Leave blank to keep current password" : "At least 10 characters", true, "", 10, 128)}
    <div class="field"><label for="user-role">Workspace role</label><select id="user-role" name="role" class="form-control"${isLastAdmin ? " disabled" : ""}>
      <option value="user"${(existing?.role || "user") === "user" ? " selected" : ""}>Normal user</option>
      <option value="admin"${existing?.role === "admin" ? " selected" : ""}>Administrator</option>
    </select>${isLastAdmin ? `<input type="hidden" name="role" value="admin"><span style="font-size:11px;color:var(--muted);margin-top:4px;display:block">At least one administrator must remain.</span>` : ""}</div>
  </div>`;
  openModal(isEditing ? "Edit user" : "Add user", isEditing
    ? "Role changes revoke sessions. At least one administrator must remain. Password resets require the user to set up their password and MFA again."
    : "New accounts must change their password and set up MFA at first sign-in.", body, isEditing ? "Save changes" : "Create user", async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(event.currentTarget));
      try {
        await api(isEditing ? `/api/users/${userID}` : "/api/users", {
          method: isEditing ? "PUT" : "POST",
          body: JSON.stringify({
            username: data.username,
            first_name: (data.first_name || "").trim(),
            last_name: (data.last_name || "").trim(),
            password: data.password,
            role: data.role
          })
        });
        closeModal();
        toast(isEditing ? "User updated" : "User created");
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    });
}