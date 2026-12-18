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
  const customers = Array.isArray(state.customers) ? state.customers : [];
  const customerOptions = [
    `<option value="">Select a customer...</option>`,
    ...customers.map((c) => {
      const label = c.contact_name ? `${c.name} (${c.contact_name})` : c.name;
      return `<option value="${escapeHTML(c.id)}" data-name="${escapeHTML(c.name || "")}">${escapeHTML(label)}</option>`;
    }),
  ].join("");

  openModal(
    "Create an event",
    "Set the dates and details to begin planning.",
    `<div class="form-grid">
      ${field("Event name", "name", "text", true, "e.g. Summer Sound Festival", true)}
      <div class="field">
        <label for="customer_id">Customer / organiser</label>
        <select id="customer_id" name="customer_id" class="form-control" required>
          ${customerOptions}
        </select>
      </div>
      ${field("Location / venue", "location", "text", true, "Venue or address", true)}
      ${field("Start date", "starts_on", "date", true, "", false, today)}
      ${field("End date", "ends_on", "date", true, "", false, today)}
    </div>`,
    "Create event",
    async (event) => {
      event.preventDefault();
      const form = event.currentTarget;
      const data = Object.fromEntries(new FormData(form));
      const select = form.querySelector("#customer_id");
      const selectedOption = select?.selectedOptions?.[0];
      const customerName = selectedOption?.dataset?.name || "";

      const payload = {
        ...data,
        customer_name: customerName,
      };
      if (data.customer_id) {
        payload.customer_id = data.customer_id;
      } else {
        delete payload.customer_id;
      }

      try {
        await api("/api/events", { method: "POST", body: JSON.stringify(payload) });
        closeModal();
        toast("Event created");
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );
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

function mapCountryToCode(country) {
  const normalized = String(country || "").trim().toLowerCase();
  const map = {
    germany: "DE",
    deutschland: "DE",
    austria: "AT",
    österreich: "AT",
    switzerland: "CH",
    schweiz: "CH",
  };
  if (map[normalized]) return map[normalized];
  if (/^[a-z]{2}$/i.test(normalized)) return normalized.toUpperCase();
  return "DE";
}

function getDefaultDueDate(daysAhead = 14) {
  const d = new Date();
  d.setDate(d.getDate() + daysAhead);
  return d.toISOString().slice(0, 10);
}

function fillInvoiceCustomerFields(customer, event) {
  const form =
    document.querySelector(".modal-backdrop .modal #modal-form") ||
    document.getElementById("modal-form");
  if (!form) {
    console.warn("[fillInvoiceCustomerFields] #modal-form not found");
    return;
  }

  const setVal = (selectors, value, { overwrite = false } = {}) => {
    const list = Array.isArray(selectors) ? selectors : [selectors];
    let el = null;
    for (const sel of list) {
      el = form.querySelector(sel);
      if (el) break;
    }
    if (!el) {
      console.warn("[fillInvoiceCustomerFields] Field not found", { selectors: list });
      return;
    }
    if (!overwrite && el.value) return;
    el.value = value ?? "";
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  };

  const email =
    customer?.email ??
    customer?.contact_email ??
    event?.customer_email ??
    "";

  setVal(["#customer_email", '[name="customer_email"]', '[type="email"]'], email, { overwrite: true });
  setVal(["#customer_name", '[name="customer_name"]', '[name="customer"]'], customer?.name || event?.customer_name || "");
  setVal(["#street", '[name="street"]', '[name="address"]'], customer?.street || "");
  setVal(["#postal_code", '[name="postal_code"]', '[name="zip"]'], customer?.postal_code || "");
  setVal(["#city", '[name="city"]'], customer?.city || "");
  setVal(["#country_code", '[name="country_code"]', '[name="country"]'], mapCountryToCode(customer?.country));
  setVal(["#currency", '[name="currency"]'], "EUR");
  setVal(["#due_date", '[name="due_date"]', '[type="date"]'], getDefaultDueDate(14));
}

async function openInvoiceFromEvent(eventID) {
  const event = state.events.find((item) => item.id === eventID);
  if (!event) {
    console.warn("[openInvoiceFromEvent] Event not found", { eventID });
    toast("Event not found", true);
    return;
  }

  try {
    const packingLinesPromise = api(`/api/events/${eventID}/packing-list`);

    let customersPromise;
    if (Array.isArray(state.customers) && state.customers.length > 0) {
      customersPromise = Promise.resolve(state.customers);
    } else {
      customersPromise = api("/api/customers").then((list) => {
        if (Array.isArray(list)) {
          state.customers = list;
        } else {
          console.warn("[openInvoiceFromEvent] /api/customers returned non-array", list);
          state.customers = [];
        }
        return state.customers;
      });
    }

    const [packingLines, customers] = await Promise.all([packingLinesPromise, customersPromise]);

    if (!Array.isArray(packingLines) || packingLines.length === 0) {
      console.warn("[openInvoiceFromEvent] Packing list empty or invalid", { eventID, packingLines });
      toast("Add equipment to the packing list before creating an invoice", true);
      return;
    }

    let customer = null;
    if (event.customer_id) {
      customer = customers.find((c) => String(c.id) === String(event.customer_id)) || null;
      if (!customer) {
        console.warn("[openInvoiceFromEvent] Customer not found by customer_id", {
          customer_id: event.customer_id,
        });
      }
    } else if (event.customer_name) {
      const targetName = String(event.customer_name).trim().toLowerCase();
      customer = customers.find((c) => (c.name || "").trim().toLowerCase() === targetName) || null;
      if (!customer) {
        console.warn("[openInvoiceFromEvent] Customer not found by customer_name", {
          customer_name: event.customer_name,
        });
      }
    }

    const startMs = Date.parse(`${event.starts_on}T00:00:00Z`);
    const endMs = Date.parse(`${event.ends_on}T00:00:00Z`);
    let days = 1;

    if (Number.isNaN(startMs) || Number.isNaN(endMs)) {
      console.warn("[openInvoiceFromEvent] Invalid event dates, falling back to 1 day", {
        starts_on: event.starts_on,
        ends_on: event.ends_on,
      });
    } else {
      const rawDays = Math.floor((endMs - startMs) / 86400000) + 1;
      if (rawDays < 1) {
        console.warn("[openInvoiceFromEvent] ends_on before starts_on, clamping to 1 day", {
          rawDays,
          starts_on: event.starts_on,
          ends_on: event.ends_on,
        });
        days = 1;
      } else {
        days = rawDays;
      }
    }

    const materialByID = new Map();
    for (const material of state.materials || []) {
      materialByID.set(String(material.id), material);
    }

    const lines = [];
    for (const line of packingLines) {
      const quantity = Number(line.quantity) || 0;
      if (quantity <= 0) {
        console.warn("[openInvoiceFromEvent] Skipping packing line with quantity <= 0", line);
        continue;
      }

      const material = materialByID.get(String(line.material_id));
      if (!material) {
        console.warn("[openInvoiceFromEvent] Material not found in state.materials", {
          material_id: line.material_id,
          line,
        });
      }

      const dailyRateCents = Number(material?.daily_rate_cents) || 0;
      const unitCents = dailyRateCents * days;

      const unitLabel = quantity === 1 ? "unit" : "units";
      const dayLabel = days === 1 ? "day" : "days";
      const description = `${line.material_name} · ${quantity} ${unitLabel} × ${days} ${dayLabel}`;

      lines.push({
        description,
        quantity,
        unit_cents: unitCents,
        tag: line.tag || "",
        tax_rate_bps: 1900,
      });
    }

    if (lines.length === 0) {
      console.warn("[openInvoiceFromEvent] No valid invoice lines generated", { eventID, packingLines });
      toast("No valid items to create an invoice", true);
      return;
    }

    const customerID = customer?.id ?? event?.customer_id ?? null;
    openDocumentModal("invoice", { event, customer, customer_id: customerID, lines });

    // Kurz warten, falls das Modal asynchron/im nächsten Tick rendert
    requestAnimationFrame(() => {
      fillInvoiceCustomerFields(customer, event);
    });
  } catch (error) {
    console.error("[openInvoiceFromEvent] Failed", error);
    toast(error?.message || "Failed to open invoice", true);
  }
}