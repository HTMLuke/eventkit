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

async function openEventModal(preselectedCustomerID = "", draftState = null) {
  if (!state.settings) {
    try {
      state.settings = await api("/api/settings");
    } catch {
      // ignore if user is not admin or settings not yet created
    }
  }

  const today = new Date().toISOString().slice(0, 10);
  const customers = Array.isArray(state.customers) ? state.customers : [];
  const preselectedStr = preselectedCustomerID ? String(preselectedCustomerID) : "";
  const draftCustomerStr = draftState?.customer_id ? String(draftState.customer_id) : "";
  const activeCustomerID = preselectedStr || draftCustomerStr;

  const customerOptions = [
    `<option value="">Select a customer...</option>`,
    ...customers.map((c) => {
      const label = c.contact_name ? `${c.name} (${c.contact_name})` : c.name;
      const selected = activeCustomerID && String(c.id) === String(activeCustomerID) ? " selected" : "";
      return `<option value="${escapeHTML(c.id)}" data-name="${escapeHTML(c.name || "")}"${selected}>${escapeHTML(label)}</option>`;
    }),
  ].join("");

  const startDefault = draftState?.starts_on || today;
  const endDefault = draftState?.ends_on || today;

  openModal(
    "Create an event",
    "Set the dates and details to begin planning.",
    `<div class="form-grid">
      ${field("Event name", "name", "text", true, "e.g. Summer Sound Festival", true, draftState?.name || "")}
      <div class="field">
        <label for="customer_id">Customer / organiser</label>
        <select id="customer_id" name="customer_id" class="form-control" required>
          ${customerOptions}
        </select>
      </div>
      ${field("Location / venue", "location", "text", true, "Venue or address", true, draftState?.location || "")}
      ${field("Start date", "starts_on", "date", true, "", false, startDefault)}
      ${field("End date", "ends_on", "date", true, "", false, endDefault)}
    </div>
    <div id="event-schedule-section" style="margin-top:16px">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;gap:8px">
        <div>
          <strong style="font-size:13px;color:var(--ink,#1d2b3e)">Daily schedule</strong>
          <div style="font-size:11px;color:var(--muted,#64748b)">Set start and end times for each day of the event.</div>
        </div>
        <button type="button" id="event-schedule-apply-all" class="text-button" hidden>Apply first day to all</button>
      </div>
      <div id="event-schedule-rows" style="display:flex;flex-direction:column;gap:8px"></div>
    </div>`,
    "Create event",
    async (event) => {
      event.preventDefault();
      const form = event.currentTarget;
      const data = Object.fromEntries(new FormData(form));
      const select = form.querySelector("#customer_id");

      if (!data.customer_id) {
        toast("Please select a customer", true);
        return;
      }

      const selectedOption = select?.selectedOptions?.[0];
      const customerName = selectedOption?.dataset?.name || "";

      const schedule = [...form.querySelectorAll(".event-schedule-row")].map((row) => ({
        date: row.dataset.date,
        start_time: row.querySelector(".schedule-start").value || "09:00",
        end_time: row.querySelector(".schedule-end").value || "17:00",
      }));

      const payload = {
        name: data.name,
        location: data.location,
        starts_on: data.starts_on,
        ends_on: data.ends_on,
        customer_name: customerName,
        schedule,
        customer_id: data.customer_id,
      };

      try {
        const created = await api("/api/events", { method: "POST", body: JSON.stringify(payload) });
        closeModal();
        toast("Event created");
        if (created?.id) {
          if (Array.isArray(state.events)) {
            const exists = state.events.some((e) => String(e.id) === String(created.id));
            if (!exists) {
              state.events = [created, ...state.events];
            }
          }
          await openPackingList(created.id);
        } else {
          await renderPage();
        }
      } catch (error) {
        toast(error.message, true);
      }
    }
  );

 const form = document.querySelector(".modal-backdrop .modal #modal-form") || document.getElementById("modal-form");
  const customerSelect = document.querySelector("#customer_id");
  const customerField = customerSelect?.closest(".field");
  const startInput = document.querySelector('[name="starts_on"]');
  const endInput = document.querySelector('[name="ends_on"]');
  const rowsContainer = document.querySelector("#event-schedule-rows");
  const applyAllBtn = document.querySelector("#event-schedule-apply-all");
  const savedTimes = new Map();

  let lastValidCustomerID = activeCustomerID;

  if (Array.isArray(draftState?.schedule)) {
    for (const entry of draftState.schedule) {
      if (entry?.date) {
        savedTimes.set(entry.date, {
          start: entry.start_time || "09:00",
          end: entry.end_time || "17:00",
        });
      }
    }
  }

  const getDraft = () => ({
    name: form?.querySelector('[name="name"]')?.value || "",
    customer_id: customerSelect?.value || lastValidCustomerID,
    location: form?.querySelector('[name="location"]')?.value || "",
    starts_on: startInput?.value || today,
    ends_on: endInput?.value || today,
    schedule: [...(rowsContainer?.querySelectorAll(".event-schedule-row") || [])].map((row) => ({
      date: row.dataset.date,
      start_time: row.querySelector(".schedule-start")?.value || "09:00",
      end_time: row.querySelector(".schedule-end")?.value || "17:00",
    })),
  });

  const runCreateNewCustomer = async () => {
    if (typeof eventCreateNewCustomer !== "function") {
      toast("eventCreateNewCustomer is not defined", true);
      return;
    }
    const draft = getDraft();
    let reopened = false;

    const created = await eventCreateNewCustomer({
      draft,
      onCancel: () => {
        reopened = true;
        openEventModal(lastValidCustomerID, draft);
      },
      onCreated: (customer, nextDraft) => {
        reopened = true;
        const normalized = customer?.customer ?? customer?.data ?? customer;
        const newID = normalized?.id ? String(normalized.id) : "";
        if (newID && Array.isArray(state.customers)) {
          const exists = state.customers.some((c) => String(c.id) === newID);
          if (!exists) state.customers = [{ ...normalized, id: newID }, ...state.customers];
        }
        openEventModal(newID || lastValidCustomerID, nextDraft || draft);
      },
    });

    if (!reopened && created?.id) {
      const newID = String(created.id);
      if (Array.isArray(state.customers)) {
        const exists = state.customers.some((c) => String(c.id) === newID);
        if (!exists) state.customers = [{ ...created, id: newID }, ...state.customers];
      }
      openEventModal(newID, draft);
    }
  };

  if (customerSelect && customerField) {
    customerField.style.position = "relative";

    customerSelect.tabIndex = -1;
    customerSelect.style.cssText = "position:absolute;opacity:0;pointer-events:none;height:0;width:0;";

    if (activeCustomerID && ![...customerSelect.options].some((o) => String(o.value) === activeCustomerID)) {
      const fallbackCustomer = customers.find((c) => String(c.id) === activeCustomerID);
      const opt = document.createElement("option");
      opt.value = activeCustomerID;
      opt.dataset.name = fallbackCustomer?.name || "";
      opt.textContent = fallbackCustomer?.contact_name
        ? `${fallbackCustomer.name} (${fallbackCustomer.contact_name})`
        : (fallbackCustomer?.name || `Customer #${activeCustomerID}`);
      customerSelect.appendChild(opt);
    }

    if (activeCustomerID) {
      customerSelect.value = activeCustomerID;
    }

    const triggerBtn = document.createElement("button");
    triggerBtn.type = "button";
    triggerBtn.className = "form-control";
    triggerBtn.style.cssText =
      "display:flex;justify-content:space-between;align-items:center;text-align:left;cursor:pointer;width:100%;";

    const menu = document.createElement("div");
    menu.className = "customer-dropdown-menu";
    menu.hidden = true;
    menu.style.cssText =
      "position:absolute;left:0;right:0;top:calc(100% + 4px);z-index:50;background:#fff;border:1px solid var(--border,#cbd5e1);border-radius:8px;box-shadow:0 10px 25px rgba(15,23,42,.12);overflow:hidden;";

    const list = document.createElement("div");
    list.style.cssText = "max-height:220px;overflow-y:auto;";

    const syncTriggerLabel = () => {
      const selected = customerSelect.selectedOptions?.[0];
      triggerBtn.innerHTML = `<span>${escapeHTML(selected?.textContent || "Select a customer...")}</span><span style="opacity:0.6">▾</span>`;
    };

    for (const opt of [...customerSelect.options]) {
      const item = document.createElement("button");
      item.type = "button";
      item.textContent = opt.textContent;
      item.style.cssText =
        "display:block;width:100%;padding:8px 12px;text-align:left;background:transparent;border:0;cursor:pointer;font-size:13px;color:var(--ink,#1d2b3e);";
      item.addEventListener("mouseenter", () => {
        item.style.background = "#f1f5f9";
      });
      item.addEventListener("mouseleave", () => {
        item.style.background = "transparent";
      });
      item.addEventListener("click", () => {
        customerSelect.value = opt.value;
        lastValidCustomerID = opt.value;
        syncTriggerLabel();
        menu.hidden = true;
      });
      list.appendChild(item);
    }

    const createLink = document.createElement("a");
    createLink.href = "#create-customer";
    createLink.textContent = "+ Create new customer";
    createLink.style.cssText =
      "display:block;padding:9px 12px;border-top:1px solid var(--border,#e2e8f0);background:#f8fafc;font-weight:600;font-size:13px;text-decoration:none;color:var(--ink,#1d2b3e);";
    createLink.addEventListener("click", async (e) => {
      e.preventDefault();
      e.stopPropagation();
      menu.hidden = true;
      await runCreateNewCustomer();
    });

    triggerBtn.addEventListener("click", () => {
      menu.hidden = !menu.hidden;
    });

    const onOutsideClick = (e) => {
      if (!document.body.contains(customerField)) {
        document.removeEventListener("click", onOutsideClick);
        return;
      }
      if (!customerField.contains(e.target)) {
        menu.hidden = true;
      }
    };
    document.addEventListener("click", onOutsideClick);

    syncTriggerLabel();
    menu.append(list, createLink);
    customerField.append(triggerBtn, menu);
  }

  const renderScheduleRows = () => {
    if (!rowsContainer || !startInput || !endInput) return;
    for (const row of rowsContainer.querySelectorAll(".event-schedule-row")) {
      savedTimes.set(row.dataset.date, {
        start: row.querySelector(".schedule-start").value,
        end: row.querySelector(".schedule-end").value,
      });
    }
    const startVal = startInput.value;
    const endVal = endInput.value;
    if (!startVal || !endVal || endVal < startVal) {
      rowsContainer.innerHTML = `<div style="font-size:12px;color:var(--muted,#64748b)">Select a valid start and end date to configure times.</div>`;
      if (applyAllBtn) applyAllBtn.hidden = true;
      return;
    }
    const days = [];
    const cursor = new Date(`${startVal}T00:00:00`);
    const last = new Date(`${endVal}T00:00:00`);
    while (cursor <= last && days.length < 60) {
      const iso = `${cursor.getFullYear()}-${String(cursor.getMonth() + 1).padStart(2, "0")}-${String(cursor.getDate()).padStart(2, "0")}`;
      const locale = state.settings?.billing?.language === "en" ? "en-US" : "de-DE";
      const weekday = cursor.toLocaleDateString(locale, { weekday: "short" });
      const label = `${weekday}, ${formatDate(iso)}`;
      days.push({ iso, label });
      cursor.setDate(cursor.getDate() + 1);
    }
    if (applyAllBtn) applyAllBtn.hidden = days.length < 2;
    rowsContainer.innerHTML = days.map(({ iso, label }) => {
      const prev = savedTimes.get(iso) || { start: "09:00", end: "17:00" };
      return `<div class="event-schedule-row" data-date="${iso}" style="display:grid;grid-template-columns:1fr auto auto auto;align-items:center;gap:8px;padding:8px 10px;border:1px solid var(--border,#e4e9ef);border-radius:8px;background:#f8fafc">
        <span style="font-size:12px;font-weight:600;color:#1d2b3e">${escapeHTML(label)}</span>
        <input type="time" class="form-control schedule-start" value="${prev.start}" required aria-label="Start time ${escapeHTML(label)}" style="width:auto;min-width:104px;padding:6px 8px">
        <span style="font-size:12px;color:var(--muted,#64748b)">–</span>
        <input type="time" class="form-control schedule-end" value="${prev.end}" required aria-label="End time ${escapeHTML(label)}" style="width:auto;min-width:104px;padding:6px 8px">
      </div>`;
    }).join("");
  };

  if (startInput && endInput) {
    startInput.addEventListener("change", () => {
      if (endInput.value && endInput.value < startInput.value) {
        endInput.value = startInput.value;
      }
      renderScheduleRows();
    });
    endInput.addEventListener("change", renderScheduleRows);
  }
  if (applyAllBtn && rowsContainer) {
    applyAllBtn.addEventListener("click", () => {
      const rows = [...rowsContainer.querySelectorAll(".event-schedule-row")];
      if (!rows.length) return;
      const firstStart = rows[0].querySelector(".schedule-start").value;
      const firstEnd = rows[0].querySelector(".schedule-end").value;
      rows.slice(1).forEach((row) => {
        row.querySelector(".schedule-start").value = firstStart;
        row.querySelector(".schedule-end").value = firstEnd;
      });
      toast("Applied first day times to all days");
    });
  }
  renderScheduleRows();
}

function deleteEvent(eventID) {
  const event = state.events.find((item) => item.id === eventID);
  const name = event?.name || "this event";
  confirmDeleteModal(
    "Delete event",
    `Delete "${name}"?`,
    `/api/events/${eventID}`,
    "Event removed",
    "Its packing list will be removed; linked documents will be kept but unlinked."
  );
}

async function openPackingList(eventID) {
  state.selectedEvent = state.events.find((event) => event.id === eventID);
  if (!state.selectedEvent) return;
  await renderPage();
}

async function renderPackingList() {
  const event = state.selectedEvent;
  const [lines, materials, eventSets, eventCases, eventStaff, allStaff] = await Promise.all([
    api(`/api/events/${event.id}/packing-list`),
    api(`/api/events/${event.id}/availability`),
    api(`/api/events/${event.id}/sets`),
    api(`/api/events/${event.id}/cases`),
    api(`/api/events/${event.id}/staff`).catch(() => []),
    api(`/api/events/${event.id}/staff-availability`).catch(() => [])
  ]);

  const setItemsList = (eventSets && eventSets.length)
    ? await Promise.all(
        eventSets.map(async (s) => {
          const setID = s.set_id ?? s.id;
          try {
            const items = await api(`/api/sets/${setID}/items`);
            return { setID: String(setID), qty: Number(s.quantity || 1), items: items || [] };
          } catch {
            return { setID: String(setID), qty: Number(s.quantity || 1), items: [] };
          }
        })
      )
    : [];

  const materialByID = new Map(state.materials.map((m) => [m.id, m]));
  const caseBadgesFor = (materialID) => {
    const m = materialByID.get(materialID);
    if (!m) return `<span class="muted">0 in single storage</span>`;
    const cases = (m.cases || []).map((c) => `<button type="button" class="badge case-link" aria-label="Open case #${escapeHTML(c.number)}${c.name ? `, ${escapeHTML(c.name)}` : ""}, ${escapeHTML(c.quantity)} units" data-action="goto-case" data-case-id="${escapeHTML(c.id)}">#${escapeHTML(c.number)}${c.name ? ` · ${escapeHTML(c.name)}` : ""} · ${escapeHTML(c.quantity)} in case</button>`);
    cases.push(`<span class="muted">${unassignedStock(m)} in single storage</span>`);
    return cases.join(" ");
  };

  // Quantities already represented by assigned cases and sets
  const coveredByAssignmentsQty = new Map();
  const addCovered = (materialID, amount) => {
    if (!materialID || amount <= 0) return;
    const key = String(materialID);
    coveredByAssignmentsQty.set(key, (coveredByAssignmentsQty.get(key) || 0) + amount);
  };

  for (const c of eventCases || []) {
    const caseID = String(c.case_id ?? c.id);
    const caseQty = Number(c.quantity || 1);
    for (const m of state.materials || []) {
      const entry = (m.cases || []).find((mc) => String(mc.id) === caseID);
      if (entry) {
        addCovered(m.id, caseQty * Number(entry.quantity || 0));
      }
    }
  }

  for (const entry of setItemsList) {
    const setQty = entry.qty;
    for (const item of entry.items) {
      const itemQty = Number(item.quantity || 1);
      if (item.type === "material" && item.material_id) {
        addCovered(item.material_id, setQty * itemQty);
      } else if (item.type === "case" && item.case_id) {
        const caseID = String(item.case_id);
        for (const m of state.materials || []) {
          const mc = (m.cases || []).find((c) => String(c.id) === caseID);
          if (mc) {
            addCovered(m.id, setQty * itemQty * Number(mc.quantity || 0));
          }
        }
      }
    }
  }

  const remainingCoveredForPicker = new Map(coveredByAssignmentsQty);

  const directMaterialRows = [];
  for (const line of lines || []) {
    if (line.source === "case" || line.source === "set" || line.from_assignment) continue;
    const qty = line.direct_quantity != null ? Number(line.direct_quantity) : Number(line.quantity || 0);
    if (qty <= 0) continue;

    directMaterialRows.push({
      type: "material",
      badge: "Material",
      title: line.material_name,
      sub: line.sku || "",
      qty,
      extra: caseBadgesFor(line.material_id),
      action: line.id ? "remove-packing-item" : null,
      lineId: line.id
    });
  }

  // Unified list for "In this event" (Sets + Cases + standalone Materials)
  const unifiedRows = [
    ...(eventSets || []).map((s) => {
      const setID = String(s.set_id ?? s.id);
      return {
        type: "set",
        badge: "Set",
        title: s.set_name,
        sub: "Bundle",
        qty: s.quantity,
        action: "remove-event-set",
        lineId: s.id,
        setId: setID
      };
    }),
    ...(eventCases || []).map((c) => ({
      type: "case",
      badge: "Case",
      title: `Case #${c.number}${c.name ? ` · ${c.name}` : ""}`,
      sub: "Direct case",
      qty: c.quantity,
      action: "remove-event-case",
      lineId: c.id,
      caseId: String(c.case_id || c.id)
    })),
    ...directMaterialRows
  ];

  const assignedSetIDs = new Set(
    (eventSets || []).map((s) => String(s.set_id ?? s.id))
  );
  const assignedCaseIDs = new Set(
    (eventCases || []).map((c) => String(c.case_id ?? c.id))
  );
  const assignedStaffIDs = new Set(
    (eventStaff || []).map((a) => String(a.staff_id))
  );

  const staffList = Array.isArray(eventStaff) ? eventStaff : [];
  const totalInEvent = unifiedRows.length + staffList.length;

  $("#page-heading").textContent = "";
  $("#content").innerHTML = `
    <div class="packing-heading"><button class="back-button" data-action="back-to-events">←</button><div><h2>${escapeHTML(event.name)}</h2><p>${escapeHTML(event.customer_name)} · ${escapeHTML(event.location)} · ${shortDate(event.starts_on)} – ${shortDate(event.ends_on)}</p></div><div style="display:flex;gap:8px;flex:0 0 auto;justify-content:flex-end"><button class="button button-secondary" data-action="quote-from-event" data-event-id="${escapeHTML(event.id)}">Create quote</button><button class="button button-primary" data-action="invoice-from-event" data-event-id="${escapeHTML(event.id)}">Create invoice</button></div></div>
    <section class="panel"><div class="panel-header"><div><div class="panel-title">Packing list</div><div class="panel-subtitle">Equipment and crew reserved for this event</div></div><span class="badge">${(lines || []).reduce((sum, line) => sum + line.quantity, 0)} units · ${staffList.length} staff</span></div>
    <div class="case-detail-grid">
      <div class="case-panel-box">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px;gap:8px">
          <strong>Add sets, cases, materials, or staff</strong>
          <select id="event-filter-type" class="search-box" style="padding:4px 6px;font-size:12px">
            <option value="all"${!state.eventFilterType || state.eventFilterType === "all" ? " selected" : ""}>All</option>
            <option value="set"${state.eventFilterType === "set" ? " selected" : ""}>Sets only</option>
            <option value="case"${state.eventFilterType === "case" ? " selected" : ""}>Cases only</option>
            <option value="material"${state.eventFilterType === "material" ? " selected" : ""}>Materials only</option>
            <option value="staff"${state.eventFilterType === "staff" ? " selected" : ""}>Staff only</option>
          </select>
        </div>
        <input id="event-material-search" class="search-box" style="width:100%;margin-bottom:10px" aria-label="Search sets, cases, materials, or staff" placeholder="⌕  Search sets, cases, materials, or staff..." value="${escapeHTML(state.eventMaterialSearch || "")}">
        <div id="event-material-picker" style="max-height:380px;overflow-y:auto;display:flex;flex-direction:column;gap:8px"></div>
      </div>
      <div class="case-panel-box">
        <strong style="display:block;margin-bottom:10px">In this event (${totalInEvent})</strong>
        ${totalInEvent ? `
          ${unifiedRows.length ? `
            <div class="table-wrap"><table><thead><tr><th>Item</th><th>Type</th><th>Qty</th><th></th></tr></thead><tbody>${unifiedRows.map((row) => {
              let rowAttrs = "";
              if (row.type === "case" && row.caseId) {
                rowAttrs = `style="cursor:pointer" data-action="goto-case" data-case-id="${escapeHTML(row.caseId)}" data-case-preview="${escapeHTML(row.caseId)}"`;
              } else if (row.type === "set" && row.setId) {
                rowAttrs = `style="cursor:pointer" data-action="open-set" data-id="${escapeHTML(row.setId)}" data-set-preview="${escapeHTML(row.setId)}"`;
              }
              return `<tr ${rowAttrs}>
                <td><strong>${escapeHTML(row.title)}</strong>${row.sub ? `<div class="sku-label">${escapeHTML(row.sub)}</div>` : ""}${row.extra ? `<div style="margin-top:4px;display:flex;gap:4px;flex-wrap:wrap">${row.extra}</div>` : ""}</td>
                <td><span class="badge">${row.badge}</span></td>
                <td>${row.qty}</td>
                <td>${row.action ? `<div class="table-actions"><button type="button" class="delete-button" data-action="${row.action}" data-event-id="${escapeHTML(event.id)}" data-line-id="${escapeHTML(row.lineId)}">Remove</button></div>` : `<span class="muted">From assignment</span>`}</td>
              </tr>`;
            }).join("")}</tbody></table></div>
          ` : `<div class="muted" style="font-size:12px">No equipment reserved yet.</div>`}

          ${staffList.length ? `
            <div style="margin-top:16px;padding-top:14px;border-top:1px solid var(--border,#e4e9ef)">
              <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">
                <strong style="font-size:13px">Staff (${staffList.length})</strong>
              </div>
              <div class="table-wrap"><table><thead><tr><th>Name</th><th>Role</th><th>Rate</th><th></th></tr></thead><tbody>
                ${staffList.map((a) => {
                  const name = [a.first_name, a.last_name].filter(Boolean).join(" ").trim() || a.username || "Unnamed";
                  return `<tr>
                    <td><strong>${escapeHTML(name)}</strong></td>
                    <td><span class="badge">${escapeHTML(a.role || "Staff")}</span></td>
                    <td>${money(a.hourly_rate_cents || 0)}/h</td>
                    <td><div class="table-actions"><button type="button" class="delete-button event-staff-remove-btn" data-staff-id="${escapeHTML(a.staff_id)}">Remove</button></div></td>
                  </tr>`;
                }).join("")}
              </tbody></table></div>
            </div>
          ` : ""}
        ` : emptyState("Your packing list is empty", "Add sets, cases, materials, or staff from the left to reserve them for this event.")}
      </div>
    </div></section>`;

  document.querySelectorAll(".event-staff-remove-btn").forEach((btn) => {
    btn.addEventListener("click", async () => {
      try {
        await api(`/api/events/${event.id}/staff/${encodeURIComponent(btn.dataset.staffId)}`, { method: "DELETE" });
        toast("Staff removed from event");
        await renderPackingList();
      } catch (error) {
        toast(error.message, true);
      }
    });
  });

  const renderPicker = () => {
    const query = (state.eventMaterialSearch || "").trim().toLowerCase();
    const hasQuery = query.length > 0;
    const filter = state.eventFilterType || "all";

    const matchingSets = (filter === "all" || filter === "set")
      ? (state.sets || []).filter((s) => {
          const isAdded = assignedSetIDs.has(String(s.id));
          if (isAdded && !hasQuery) return false;
          return !hasQuery || `${s.name || ""}`.toLowerCase().includes(query);
        })
      : [];

    const matchingCases = (filter === "all" || filter === "case")
      ? (state.cases || []).filter((c) => {
          const isAdded = assignedCaseIDs.has(String(c.id));
          if (isAdded && !hasQuery) return false;
          return !hasQuery || `#${c.number} ${c.name || ""}`.toLowerCase().includes(query);
        })
      : [];

    const matchingMaterials = (filter === "all" || filter === "material")
      ? materials.filter((item) => {
          const covered = remainingCoveredForPicker.get(String(item.id)) || 0;
          const remainingAvailable = Math.max(0, Number(item.available_now || 0) - covered);
          if (remainingAvailable <= 0 && !hasQuery) return false;
          const full = materialByID.get(item.id) || item;
          const caseText = (full.cases || []).map((c) => `#${c.number} ${c.name || ""}`).join(" ");
          return !hasQuery || `${item.name} ${item.sku} ${full.tag || ""} ${caseText}`.toLowerCase().includes(query);
        })
      : [];

    const matchingStaff = (filter === "all" || filter === "staff")
      ? (allStaff || []).filter((s) => {
          const isAdded = assignedStaffIDs.has(String(s.id));
          if (isAdded && !hasQuery) return false;
          if (s.available === false && !hasQuery) return false;
          const name = [s.first_name, s.last_name].filter(Boolean).join(" ").trim() || s.username || "";
          return !hasQuery || `${name} ${s.role || ""} ${s.username || ""}`.toLowerCase().includes(query);
        })
      : [];

    const picker = $("#event-material-picker");
    if (!matchingSets.length && !matchingCases.length && !matchingMaterials.length && !matchingStaff.length) {
      picker.innerHTML = `<div class="muted" style="padding:16px;text-align:center">No matching sets, cases, materials, or staff.</div>`;
      return;
    }

    const setRows = matchingSets.map((s) => {
      const isAdded = assignedSetIDs.has(String(s.id));
      return `<div class="case-picker-row"${isAdded ? ` style="opacity:0.65"` : ""}>
        <div style="min-width:0;flex:1">
          <div style="font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${escapeHTML(s.name)}</div>
          <div style="font-size:12px;display:flex;gap:6px;align-items:center"><span class="badge">Set</span><span class="muted">${s.item_count != null ? `${s.item_count} item${s.item_count === 1 ? "" : "s"}` : "Bundle"}</span>${isAdded ? `<span class="badge">Unavailable</span>` : ""}</div>
        </div>
        <div class="case-picker-controls">
          ${isAdded
            ? `<button type="button" class="button button-secondary button-small" disabled aria-disabled="true">Unavailable</button>`
            : `<button type="button" class="button button-primary button-small" data-action="add-event-set" data-id="${escapeHTML(s.id)}">Add</button>`
          }
        </div>
      </div>`;
    }).join("");

    const caseRows = matchingCases.map((c) => {
      const isAdded = assignedCaseIDs.has(String(c.id));
      return `<div class="case-picker-row"${isAdded ? ` style="opacity:0.65"` : ""}>
        <div style="min-width:0;flex:1;cursor:pointer" data-action="goto-case" data-case-id="${escapeHTML(c.id)}" data-case-preview="${escapeHTML(c.id)}">
          <div style="font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">Case #${escapeHTML(c.number)}${c.name ? ` · ${escapeHTML(c.name)}` : ""}</div>
          <div style="font-size:12px;display:flex;gap:6px;align-items:center"><span class="badge">Case</span>${isAdded ? `<span class="badge">Unavailable</span>` : ""}</div>
        </div>
        <div class="case-picker-controls">
          ${isAdded
            ? `<button type="button" class="button button-secondary button-small" disabled aria-disabled="true">Unavailable</button>`
            : `<button type="button" class="button button-primary button-small" data-action="add-event-case" data-id="${escapeHTML(c.id)}">Add</button>`
          }
        </div>
      </div>`;
    }).join("");

    const materialRows = matchingMaterials.map((item) => {
      const covered = remainingCoveredForPicker.get(String(item.id)) || 0;
      const remainingAvailable = Math.max(0, Number(item.available_now || 0) - covered);
      const isExhausted = remainingAvailable <= 0;
      const coveredNote = covered > 0 ? ` · ${covered} covered by assignments` : "";
      return `<div class="case-picker-row"${isExhausted ? ` style="opacity:0.65"` : ""}>
        <div style="min-width:0;flex:1">
          <div style="font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${escapeHTML(item.name)}</div>
          <div style="font-size:12px;display:flex;gap:6px;align-items:center;flex-wrap:wrap"><span class="badge">Material</span><span class="muted">${escapeHTML(item.sku)} · ${remainingAvailable} available${escapeHTML(coveredNote)}</span>${isExhausted ? `<span class="badge">Unavailable</span>` : ""}${caseBadgesFor(item.id)}</div>
        </div>
        <div class="case-picker-controls">
          ${isExhausted
            ? `<button type="button" class="button button-secondary button-small" disabled aria-disabled="true">Unavailable</button>`
            : `<input type="number" min="1" max="${remainingAvailable}" value="1" data-event-qty-for="${escapeHTML(item.id)}" style="width:64px;padding:4px 6px">
               <button type="button" class="button button-primary button-small" data-action="quick-add-packing-item" data-event-id="${escapeHTML(event.id)}" data-id="${escapeHTML(item.id)}">Add</button>`
          }
        </div>
      </div>`;
    }).join("");

    const staffRows = matchingStaff.map((s) => {
      const isAdded = assignedStaffIDs.has(String(s.id));
      const isBooked = !isAdded && s.available === false;
      const name = [s.first_name, s.last_name].filter(Boolean).join(" ").trim() || s.username || "Unnamed";
      return `<div class="case-picker-row"${isAdded || isBooked ? ` style="opacity:0.55"` : ""}>
        <div style="min-width:0;flex:1">
          <div style="font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${escapeHTML(name)}</div>
          <div style="font-size:12px;display:flex;gap:6px;align-items:center;flex-wrap:wrap">
            <span class="badge">Staff</span>
            <span class="muted">${escapeHTML(s.role || "Crew")} · ${money(s.hourly_rate_cents || 0)}/h</span>
            ${isAdded
              ? `<span class="badge">Unavailable</span>`
              : isBooked
                ? `<span class="availability"><i class="stock-dot low"></i>Booked: ${escapeHTML(s.conflict_event_name || "another event")}</span>`
                : `<span class="availability"><i class="stock-dot"></i>Available</span>`
            }
          </div>
        </div>
        <div class="case-picker-controls">
          ${isAdded
            ? `<button type="button" class="button button-secondary button-small" disabled aria-disabled="true">Unavailable</button>`
            : isBooked
              ? `<button type="button" class="button button-secondary button-small" disabled aria-disabled="true">Unavailable</button>`
              : `<button type="button" class="button button-primary button-small event-staff-add-btn" data-staff-id="${escapeHTML(s.id)}">Add</button>`
          }
        </div>
      </div>`;
    }).join("");

    picker.innerHTML = setRows + caseRows + materialRows + staffRows;

    picker.querySelectorAll("[data-event-qty-for]").forEach((input) => {
      input.addEventListener("input", () => {
        const max = Number(input.max || 0);
        if (Number(input.value) > max) input.value = max;
        if (Number(input.value) < 1 && max >= 1) input.value = 1;
      });
    });

    picker.querySelectorAll(".event-staff-add-btn").forEach((btn) => {
      btn.addEventListener("click", async () => {
        try {
          await api(`/api/events/${event.id}/staff`, {
            method: "POST",
            body: JSON.stringify({ staff_id: btn.dataset.staffId })
          });
          toast("Staff added to event");
          await renderPackingList();
        } catch (error) {
          toast(error.message, true);
        }
      });
    });
  };

  renderPicker();
  $("#event-material-search").addEventListener("input", (e) => {
    state.eventMaterialSearch = e.target.value;
    renderPicker();
  });
  $("#event-filter-type").addEventListener("change", (e) => {
    state.eventFilterType = e.target.value;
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
    handleStockMutationError(error, "Move to Event", async (resolution) => {
      await api(`/api/events/${eventID}/packing-list`, { method: "POST", body: JSON.stringify({ material_id: form.get("material_id"), quantity: Number(form.get("quantity")), ...resolution }) });
    }, "Equipment added to packing list");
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
    handleStockMutationError(error, "Move to Event", async (resolution) => {
      await api(`/api/events/${eventID}/packing-list`, { method: "POST", body: JSON.stringify({ material_id: materialID, quantity, ...resolution }) });
    }, "Equipment added to packing list");
  }
}

async function addEventAssignment(type, idFromBtn) {
  const eventID = state.selectedEvent?.id;
  const isSet = type === "set";
  const selectedID = idFromBtn || $(`#event-${type}-select`)?.value;
  const quantity = 1;
  if (!eventID || !selectedID) return;

  try {
    const [packingLines, eventCases, eventSets] = await Promise.all([
      api(`/api/events/${eventID}/packing-list`),
      api(`/api/events/${eventID}/cases`),
      api(`/api/events/${eventID}/sets`)
    ]);

    let overlappingCases = [];
    const neededByMaterial = new Map();
    const addNeeded = (materialID, amount) => {
      if (!materialID || amount <= 0) return;
      const key = String(materialID);
      neededByMaterial.set(key, (neededByMaterial.get(key) || 0) + amount);
    };

    if (isSet) {
      const setItems = await api(`/api/sets/${selectedID}/items`);
      const setCaseIDs = new Set(
        (setItems || [])
          .filter((item) => item.type === "case" && item.case_id)
          .map((item) => String(item.case_id))
      );

      overlappingCases = (eventCases || []).filter((c) =>
        setCaseIDs.has(String(c.case_id ?? c.id))
      );

      for (const item of setItems || []) {
        const itemQty = Number(item.quantity || 1);
        if (item.type === "material" && item.material_id) {
          addNeeded(item.material_id, quantity * itemQty);
        } else if (item.type === "case" && item.case_id) {
          const caseID = String(item.case_id);
          for (const m of state.materials || []) {
            const mc = (m.cases || []).find((c) => String(c.id) === caseID);
            if (mc) addNeeded(m.id, quantity * itemQty * Number(mc.quantity || 0));
          }
        }
      }
    } else {
      const caseID = String(selectedID);
      for (const m of state.materials || []) {
        const mc = (m.cases || []).find((c) => String(c.id) === caseID);
        if (mc) addNeeded(m.id, quantity * Number(mc.quantity || 0));
      }
    }

    // Coverage from OTHER existing assignments in this event (excluding overlapping cases that would be removed)
    const overlappingCaseIDs = new Set(overlappingCases.map((c) => String(c.id)));
    const otherAssignedQty = new Map();
    const addOther = (materialID, amount) => {
      if (!materialID || amount <= 0) return;
      const key = String(materialID);
      otherAssignedQty.set(key, (otherAssignedQty.get(key) || 0) + amount);
    };

    for (const c of eventCases || []) {
      if (overlappingCaseIDs.has(String(c.id))) continue;
      const caseID = String(c.case_id ?? c.id);
      const caseQty = Number(c.quantity || 1);
      for (const m of state.materials || []) {
        const entry = (m.cases || []).find((mc) => String(mc.id) === caseID);
        if (entry) addOther(m.id, caseQty * Number(entry.quantity || 0));
      }
    }

    if (eventSets && eventSets.length) {
      const otherSetItemsList = await Promise.all(
        eventSets.map(async (s) => {
          const setID = s.set_id ?? s.id;
          try {
            const items = await api(`/api/sets/${setID}/items`);
            return { qty: Number(s.quantity || 1), items: items || [] };
          } catch {
            return { qty: Number(s.quantity || 1), items: [] };
          }
        })
      );
      for (const entry of otherSetItemsList) {
        for (const item of entry.items) {
          const itemQty = Number(item.quantity || 1);
          if (item.type === "material" && item.material_id) {
            addOther(item.material_id, entry.qty * itemQty);
          } else if (item.type === "case" && item.case_id) {
            const caseID = String(item.case_id);
            for (const m of state.materials || []) {
              const mc = (m.cases || []).find((c) => String(c.id) === caseID);
              if (mc) addOther(m.id, entry.qty * itemQty * Number(mc.quantity || 0));
            }
          }
        }
      }
    }

    // Check individual packing-list lines for stock conflicts
    const materialConflicts = [];
    for (const [key, neededQty] of neededByMaterial.entries()) {
      const m = (state.materials || []).find((mat) => String(mat.id) === key);
      if (!m) continue;
      const total = Number(m.total_quantity || 0);
      const directLines = (packingLines || []).filter(
        (line) => line.id && String(line.material_id) === key && line.source !== "case" && line.source !== "set" && !line.from_assignment
      );
      const directQty = directLines.reduce((sum, l) => sum + Number((l.direct_quantity != null ? l.direct_quantity : l.quantity) || 0), 0);
      const inOtherQty = otherAssignedQty.get(key) || 0;
      const overflow = inOtherQty + directQty + neededQty - total;

      if (overflow > 0) {
        materialConflicts.push({
          material: m,
          total,
          neededQty,
          directQty,
          directLines,
          inOtherQty,
          overflow,
          reduceBy: Math.min(directQty, overflow),
          unresolvable: overflow > directQty
        });
      }
    }

    if (overlappingCases.length || materialConflicts.length) {
      const targetLabel = isSet
        ? ((state.sets || []).find((s) => String(s.id) === String(selectedID))?.name || "this set")
        : (() => {
            const c = (state.cases || []).find((item) => String(item.id) === String(selectedID));
            return c ? `Case #${c.number}${c.name ? ` · ${c.name}` : ""}` : "this case";
          })();

      const hasUnresolvable = materialConflicts.some((c) => c.unresolvable);

      const caseRowsHTML = overlappingCases.map((c) => {
        const label = `Case #${c.number}${c.name ? ` · ${c.name}` : ""}`;
        return `<div style="padding:8px 0;border-bottom:1px solid var(--border)">
          <strong>${escapeHTML(label)}</strong>
          <div class="muted" style="font-size:12px">Already assigned to this event (${c.quantity} ${c.quantity === 1 ? "unit" : "units"}) · will be removed because ${escapeHTML(targetLabel)} includes it.</div>
        </div>`;
      }).join("");

      const materialRowsHTML = materialConflicts.map((c) => {
        const newDirect = Math.max(0, c.directQty - c.reduceBy);
        return `<div style="padding:8px 0;border-bottom:1px solid var(--border)">
          <div><strong>${escapeHTML(c.material.name)}</strong> <span class="muted">(${escapeHTML(c.material.sku)})</span></div>
          <div style="font-size:13px;margin-top:4px">
            Needed by ${isSet ? "set" : "case"}: <strong>${c.neededQty}</strong> · Direct in event: <strong>${c.directQty}</strong>${c.inOtherQty > 0 ? ` · Other assignments: <strong>${c.inOtherQty}</strong>` : ""} · Total stock: <strong>${c.total}</strong>
          </div>
          <div class="muted" style="font-size:12px;margin-top:2px">
            ${c.unresolvable
              ? `Not enough direct stock in this event to free up the missing ${c.overflow} automatically.`
              : newDirect === 0
                ? `→ Removes the ${c.reduceBy} individual unit(s) from this event.`
                : `→ Reduces individual booking in this event from ${c.directQty} to ${newDirect} (−${c.reduceBy}).`
            }
          </div>
        </div>`;
      }).join("");

      const buttonLabel = overlappingCases.length && materialConflicts.length
        ? `Remove conflicting items & add ${isSet ? "set" : "case"}`
        : overlappingCases.length
          ? "Remove case & add set"
          : `Reduce individual & add ${isSet ? "set" : "case"}`;

      openModal(
        `Conflict adding ${isSet ? "set" : "case"}`,
        `${targetLabel} overlaps with items already in this event.`,
        `<div>
          <p style="margin-top:0">To add <strong>${escapeHTML(targetLabel)}</strong> without exceeding stock or duplicating items, adjust the following in this event:</p>
          ${caseRowsHTML}
          ${materialRowsHTML}
        </div>`,
        hasUnresolvable ? null : buttonLabel,
        hasUnresolvable
          ? null
          : async (event) => {
              event.preventDefault();
              try {
                for (const c of overlappingCases) {
                  await api(`/api/events/${eventID}/cases/${c.id}`, { method: "DELETE" });
                }
                for (const c of materialConflicts) {
                  let toRemove = c.reduceBy;
                  for (const line of c.directLines) {
                    if (toRemove <= 0) break;
                    const lineQty = Number((line.direct_quantity != null ? line.direct_quantity : line.quantity) || 0);
                    const keepQty = lineQty > toRemove ? lineQty - toRemove : 0;
                    await api(`/api/events/${eventID}/packing-list/${line.id}`, { method: "DELETE" });
                    if (keepQty > 0) {
                      await api(`/api/events/${eventID}/packing-list`, {
                        method: "POST",
                        body: JSON.stringify({
                          material_id: c.material.id,
                          quantity: keepQty
                        })
                      });
                    }
                    toRemove -= Math.min(lineQty, toRemove);
                  }
                }
                closeModal();
                await executeAddEventAssignment(eventID, type, selectedID, quantity);
              } catch (error) {
                toast(error.message, true);
              }
            }
      );
      return;
    }
  } catch (error) {
    toast(error.message, true);
    return;
  }

  await executeAddEventAssignment(eventID, type, selectedID, quantity);
}

async function executeAddEventAssignment(eventID, type, selectedID, quantity) {
  const isSet = type === "set";
  const url = `/api/events/${eventID}/${isSet ? "sets" : "cases"}`;
  const body = isSet ? { set_id: selectedID, quantity } : { case_id: selectedID, quantity };
  const successMessage = isSet ? "Set added to event" : "Case added to event";
  const actionLabel = isSet ? "Move to Set" : "Move to Case";
  try {
    await api(url, { method: "POST", body: JSON.stringify(body) });
    toast(successMessage);
    await loadCommon();
    await renderPage();
  } catch (error) {
    handleStockMutationError(error, actionLabel, async (resolution) => {
      await api(url, { method: "POST", body: JSON.stringify({ ...body, ...resolution }) });
    }, successMessage);
  }
}

async function removeEventAssignment(type, eventID, lineID) {
  const url = `/api/events/${eventID}/${type === "set" ? "sets" : "cases"}/${lineID}`;
  try {
    await api(url, { method: "DELETE" });
    toast(type === "set" ? "Set removed from event" : "Case removed from event");
    await loadCommon();
    await renderPage();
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

async function openInvoiceFromEvent(eventID, kind = "invoice") {
  const event = state.events.find((item) => item.id === eventID);
  if (!event) {
    console.warn("[openInvoiceFromEvent] Event not found", { eventID });
    toast("Event not found", true);
    return;
  }

  try {
    const packingLinesPromise = api(`/api/events/${eventID}/packing-list`);
    const eventStaffPromise = api(`/api/events/${eventID}/staff`).catch(() => []);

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

    const [packingLines, eventStaff, customers] = await Promise.all([
      packingLinesPromise,
      eventStaffPromise,
      customersPromise,
    ]);

    const hasPacking = Array.isArray(packingLines) && packingLines.length > 0;
    const hasStaff = Array.isArray(eventStaff) && eventStaff.length > 0;

    if (!hasPacking && !hasStaff) {
      console.warn("[openInvoiceFromEvent] Packing list and staff empty or invalid", {
        eventID,
        packingLines,
        eventStaff,
      });
      toast("Add equipment or staff to the packing list before creating an invoice", true);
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
    for (const line of packingLines || []) {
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

    const calcEventHours = () => {
      if (Array.isArray(event.schedule) && event.schedule.length > 0) {
        let total = 0;
        for (const entry of event.schedule) {
          const [sh, sm] = String(entry.start_time || "09:00").split(":").map(Number);
          const [eh, em] = String(entry.end_time || "17:00").split(":").map(Number);
          const diff = (eh * 60 + (em || 0) - (sh * 60 + (sm || 0))) / 60;
          if (diff > 0) total += diff;
        }
        if (total > 0) return total;
      }
      return days * 8;
    };

    const billableHours = Math.max(1, Math.round(calcEventHours()));

    for (const member of eventStaff || []) {
      const hourlyRateCents = Number(member.hourly_rate_cents) || 0;
      const name =
        [member.first_name, member.last_name].filter(Boolean).join(" ").trim() ||
        member.username ||
        "Staff";
      const rawRole = String(member.role || "").trim();
      const isDefaultRole = ["staff", "crew", "personal", "mitarbeiter"].includes(rawRole.toLowerCase());
      const rolePart = rawRole && !isDefaultRole ? ` (${rawRole})` : "";
      const hourLabel = billableHours === 1 ? "hour" : "hours";

      lines.push({
        description: `${name}${rolePart} · ${billableHours} ${hourLabel}`,
        quantity: billableHours,
        unit_cents: hourlyRateCents,
        tag: "Staff",
        tax_rate_bps: 1900,
      });
    }

    if (lines.length === 0) {
      console.warn("[openInvoiceFromEvent] No valid invoice lines generated", {
        eventID,
        packingLines,
        eventStaff,
      });
      toast("No valid items to create an invoice", true);
      return;
    }

    const customerID = customer?.id ?? event?.customer_id ?? null;
    openDocumentModal(kind, { event, customer, customer_id: customerID, lines });

    requestAnimationFrame(() => {
      fillInvoiceCustomerFields(customer, event);
    });
  } catch (error) {
    console.error("[openInvoiceFromEvent] Failed", error);
    toast(error?.message || "Failed to open invoice", true);
  }
}

function eventCreateNewCustomer({ draft = null, onCancel = null, onCreated = null } = {}) {
  return new Promise((resolve) => {
    let settled = false;

    const cleanup = () => {
      document.removeEventListener("click", handleBackdropOrCancel, true);
      document.removeEventListener("keydown", handleEscape, true);
    };

    const finishCreated = async (rawCustomer) => {
      if (settled) return;
      settled = true;
      cleanup();

      const customer = normalizeCreatedCustomer(rawCustomer);

      if (typeof loadCommon === "function") {
        await loadCommon();
      }

      if (customer && Array.isArray(state.customers)) {
        const exists = state.customers.some((c) => String(c.id) === customer.id);
        if (!exists) state.customers = [customer, ...state.customers];
      }

      const nextDraft = draft ? { ...draft, customer_id: customer?.id || "" } : null;

      if (typeof onCreated === "function") {
        await onCreated(customer, nextDraft);
      } else if (typeof openEventModal === "function") {
        await openEventModal(customer?.id || "", nextDraft);
      }
      resolve(customer || null);
    };

    const finishCancelled = async () => {
      if (settled) return;
      settled = true;
      cleanup();

      if (typeof onCancel === "function") {
        await onCancel();
      } else if (typeof openEventModal === "function") {
        await openEventModal(draft?.customer_id || "", draft);
      }
      resolve(null);
    };

    const handleBackdropOrCancel = (e) => {
      const target = e.target;
      if (!target || typeof target.closest !== "function") return;
      if (
        target.matches('.modal-backdrop, .modal-close, [data-modal-close], [data-action="close-modal"]') ||
        target.closest('.modal-close, [data-modal-close], [data-action="close-modal"]')
      ) {
        setTimeout(() => {
          const stillOpen = document.querySelector(".modal-backdrop.open, .modal-backdrop:not([hidden])");
          if (!stillOpen && !settled) void finishCancelled();
        }, 0);
      }
    };

    const handleEscape = (e) => {
      if (e.key === "Escape") {
        setTimeout(() => {
          const stillOpen = document.querySelector(".modal-backdrop.open, .modal-backdrop:not([hidden])");
          if (!stillOpen && !settled) void finishCancelled();
        }, 0);
      }
    };

    document.addEventListener("click", handleBackdropOrCancel, true);
    document.addEventListener("keydown", handleEscape, true);

    if (typeof closeModal === "function") {
      closeModal();
    }
    openCustomerModal(null, { onCreated: finishCreated });
  });
}

function normalizeCreatedCustomer(resp) {
  const customer = resp?.customer ?? resp?.data ?? resp;
  const id = customer?.id ?? resp?.id ?? null;
  if (!id) return null;
  return { ...customer, id: String(id) };
}