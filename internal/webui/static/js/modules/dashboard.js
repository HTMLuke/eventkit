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
  return `<div class="table-wrap"><table><thead><tr><th>Material</th><th>Tag</th><th>Cases</th><th>In stock</th><th>Available now</th><th>Weight</th><th>Daily rate</th>${actions ? "<th></th>" : ""}</tr></thead><tbody>
    ${items.map((item) => `<tr><td><div class="material-name">${item.has_picture ? `<img class="item-thumb item-thumb-img" src="/api/materials/${escapeHTML(item.id)}/picture" alt="${escapeHTML(item.name)}" data-action="preview-material-picture" data-id="${escapeHTML(item.id)}">` : `<span class="item-thumb">▦</span>`}<span>${escapeHTML(item.name)}<span class="sku-label">${escapeHTML(item.sku)}</span></span></div></td><td>${escapeHTML(item.tag || "Untagged")}</td><td>${caseBadges(item.cases)}</td><td>${item.total_quantity}</td><td><span class="availability"><i class="stock-dot ${item.available_now < Math.max(1, item.total_quantity * .2) ? "low" : ""}"></i>${item.available_now} available</span></td><td>${item.weight_grams > 0 ? `${(item.weight_grams / 1000).toFixed(2)} kg` : "—"}</td><td>${money(item.daily_rate_cents)}</td>${actions ? `<td><div class="table-actions"><button type="button" class="button button-secondary button-small" aria-label="Edit ${escapeHTML(item.name)}" data-action="edit-material" data-id="${escapeHTML(item.id)}">Edit</button><button type="button" class="delete-button" aria-label="Remove ${escapeHTML(item.name)}" data-action="delete-material" data-id="${escapeHTML(item.id)}">Remove</button></div></td>` : ""}</tr>`).join("")}
    </tbody></table></div>`;
}

function eventList(events) {
  if (!events.length) return emptyState("Nothing on the calendar yet", "Create an event to start a packing list.", "Create event", "add-event");
  return `<div class="event-list">${events.map((event) => {
    const d = monthDay(event.starts_on);
    return `<div class="event-row" data-action="open-packing-list" data-event-id="${escapeHTML(event.id)}" tabindex="0"><div class="event-date"><span>${d.month}</span><strong>${d.day}</strong></div><div class="event-info"><strong>${escapeHTML(event.name)}</strong><span>${escapeHTML(event.customer_name)} · ${escapeHTML(event.location)}</span></div><span class="badge event-status">Confirmed</span></div>`;
  }).join("")}</div>`;
}