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
    } catch (error) {
      toast(error.message, true);
    }
  });
}