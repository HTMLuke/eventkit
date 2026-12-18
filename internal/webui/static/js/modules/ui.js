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

function openModal(title, subtitle, body, submitLabel, onSubmit, cancelLabel = "Cancel") {
  $("#modal-root").innerHTML = `<div class="modal-backdrop" data-action="close-modal-backdrop"><section class="modal" role="dialog" aria-modal="true" aria-labelledby="modal-title">
    <header class="modal-header"><div><h2 id="modal-title">${escapeHTML(title)}</h2><p>${escapeHTML(subtitle)}</p></div><button type="button" class="modal-close" data-action="close-modal" aria-label="Close">×</button></header>
    <form id="modal-form"><div class="modal-body">${body}</div>${submitLabel ? `<footer class="modal-footer"><button type="button" class="button button-secondary" data-action="close-modal">${escapeHTML(cancelLabel)}</button><button class="button button-primary">${escapeHTML(submitLabel)}</button></footer>` : ""}</form></section></div>`;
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

function openConflictResolutionModal(error, onResolve, actionLabel = "Move to Set/Case") {
  const seen = new Set();
  const conflicts = (error.conflicts || []).map((conflict) => {
    const bookings = (conflict.direct_bookings || []).filter((booking) => {
      if (!booking.packing_line_id || seen.has(booking.packing_line_id)) return false;
      seen.add(booking.packing_line_id);
      return true;
    });
    const availableBookings = bookings.length
      ? `<div class="conflict-bookings"><strong>Reduce an individual booking in another event:</strong>${bookings.map((booking) => `
          <label><input type="checkbox" value="${escapeHTML(booking.packing_line_id)}">
            <span>${escapeHTML(booking.event_name)} · ${booking.quantity} currently booked</span>
          </label>`).join("")}</div>`
      : `<p class="muted">There is no conflicting individual booking in another event that can be reduced automatically.</p>`;
    return `<article class="conflict-item">
      <strong>${escapeHTML(conflict.event_name)}</strong>
      <div>${escapeHTML(conflict.material_name)}: need ${conflict.needed}, ${conflict.available} available; short ${conflict.missing}.</div>
      ${availableBookings}
    </article>`;
  }).join("");

  openModal(
    "Material availability conflict",
    "Cancel / keep existing event bookings, or choose bookings to reduce and move the needed stock.",
    `<p class="conflict-warning">This change will not be applied unless you choose to reduce existing individual bookings.</p>
      <div class="conflict-list">${conflicts}</div>`,
    actionLabel,
    async (event) => {
      event.preventDefault();
      const packingLineIDs = [...event.currentTarget.querySelectorAll('input[type="checkbox"]:checked')].map((input) => input.value);
      if (!packingLineIDs.length) {
        toast("Choose an existing individual booking to reduce, or cancel this change.", true);
        return;
      }
      try {
        await onResolve(packingLineIDs);
        closeModal();
      } catch (resolveError) {
        if (resolveError.status === 409 && resolveError.conflicts?.length) {
          openConflictResolutionModal(resolveError, onResolve, actionLabel);
        } else {
          toast(resolveError.message, true);
        }
      }
    },
    "Keep existing Event"
  );
}

function handleStockMutationError(error, actionLabel, retry, successMessage) {
  if (error.status !== 409 || !error.conflicts?.length) {
    toast(error.message, true);
    return;
  }
  openConflictResolutionModal(error, async (packingLineIDs) => {
    await retry({ resolve: "remove_from_events", packing_line_ids: packingLineIDs });
    toast(successMessage);
    await loadCommon();
    await renderPage();
  }, actionLabel);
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