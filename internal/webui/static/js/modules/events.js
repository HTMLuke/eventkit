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
      closeModal();
      toast("Event created");
      await renderPage();
    } catch (error) {
      toast(error.message, true);
    }
  });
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

async function openPackingList(eventID) {
  state.selectedEvent = state.events.find((event) => event.id === eventID);
  if (!state.selectedEvent) return;
  await renderPage();
}

async function renderPackingList() {
  const event = state.selectedEvent;
  const [lines, materials] = await Promise.all([
    api(`/api/events/${event.id}/packing-list`),
    api(`/api/events/${event.id}/availability`)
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
      return !query || `${item.name} ${item.sku} ${full.tag || ""} ${caseText}`.toLowerCase().includes(query);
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
  } catch (error) {
    toast(error.message, true);
  }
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

async function removePackingItem(eventID, lineID) {
  try {
    await api(`/api/events/${eventID}/packing-list/${lineID}`, { method: "DELETE" });
    toast("Item removed");
    await renderPage();
  } catch (error) {
    toast(error.message, true);
  }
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