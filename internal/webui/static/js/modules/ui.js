function setFilter(value) {
  state.filter = value;
  const input = document.activeElement;
  const position = input?.selectionStart;
  renderPage().then(() => {
    const next = $('[data-action="set-filter"]');
    if (next) {
      next.focus();
      next.setSelectionRange(position, position);
    }
  });
}

function emptyState(title, message, action, actionName) {
  return `<div class="empty-state"><strong>${escapeHTML(title)}</strong>${escapeHTML(message)}${action ? `<br><br><button class="button button-secondary button-small" data-action="${escapeHTML(actionName)}">＋ ${escapeHTML(action)}</button>` : ""}</div>`;
}

function openModal(title, subtitle, body, submitLabel, onSubmit) {
  $("#modal-root").innerHTML = `<div class="modal-backdrop" data-action="close-modal-backdrop"><section class="modal" role="dialog" aria-modal="true" aria-labelledby="modal-title">
    <header class="modal-header"><div><h2 id="modal-title">${escapeHTML(title)}</h2><p>${escapeHTML(subtitle)}</p></div><button type="button" class="modal-close" data-action="close-modal" aria-label="Close">×</button></header>
    <form id="modal-form"><div class="modal-body">${body}</div>${submitLabel ? `<footer class="modal-footer"><button type="button" class="button button-secondary" data-action="close-modal">Cancel</button><button class="button button-primary">${escapeHTML(submitLabel)}</button></footer>` : ""}</form></section></div>`;
  if (onSubmit) $("#modal-form").addEventListener("submit", onSubmit);
  $(".modal-backdrop").addEventListener("keydown", (event) => {
    if (event.key === "Escape") closeModal();
  });
  $(".modal-backdrop").tabIndex = -1;
  $(".modal-backdrop").focus();
}

function closeModal() {
  $("#modal-root").textContent = "";
}

function field(label, name, type = "text", required = true, placeholder = "", full = false, value = "", minLength, maxLength) {
  const lengthAttributes = `${minLength ? ` minlength="${minLength}"` : ""}${maxLength ? ` maxlength="${maxLength}"` : ""}`;
  return `<div class="field${full ? " full" : ""}"><label for="${escapeHTML(name)}">${escapeHTML(label)}</label><input id="${escapeHTML(name)}" name="${escapeHTML(name)}" class="form-control" type="${escapeHTML(type)}" ${required ? "required" : ""}${lengthAttributes} placeholder="${escapeHTML(placeholder)}" value="${escapeHTML(value)}"></div>`;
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