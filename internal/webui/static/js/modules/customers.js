const CUSTOMER_COUNTRIES = [
  "Germany",
  "Austria",
  "Switzerland",
  "Belgium",
  "Netherlands",
  "France",
  "Italy",
  "Luxembourg",
  "Denmark",
  "Poland",
  "Czechia",
  "Spain",
  "United Kingdom",
  "United States",
];

function renderCountryField(selectedCountry) {
  const options = [...CUSTOMER_COUNTRIES];
  if (selectedCountry && !options.includes(selectedCountry)) {
    options.unshift(selectedCountry);
  }
  const optionHTML = options
    .map((country) => `<option value="${escapeHTML(country)}"${country === selectedCountry ? " selected" : ""}>${escapeHTML(country)}</option>`)
    .join("");

  return `<div class="field">
    <label for="country">Country</label>
    <select id="country" name="country" class="form-control">${optionHTML}</select>
  </div>`;
}

function renderCustomers() {
  const query = (state.customerFilter || state.filter || "").trim().toLowerCase();
  const customers = Array.isArray(state.customers) ? state.customers : [];
  const rows = customers.filter((c) => {
    if (!query) return true;
    const haystack = [
      c.name,
      c.contact_name,
      c.email,
      c.phone,
      c.street,
      c.postal_code,
      c.city,
      c.country,
      c.vat_id,
      c.notes,
    ]
      .filter(Boolean)
      .join(" ")
      .toLowerCase();
    return haystack.includes(query);
  });

  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">Customers <span class="nav-count">(${customers.length})</span></div>
        <div class="panel-subtitle">Manage clients, billing contacts, and VAT details</div>
      </div>
      <div class="section-tools">
        <input class="search-box" placeholder="⌕  Search customers..." value="${escapeHTML(query)}" data-action="set-customer-filter">
      </div>
    </div>
    ${rows.length
      ? `<div class="table-wrap"><table><thead><tr><th>Customer</th><th>Contact</th><th>Location</th><th>Events</th><th></th></tr></thead><tbody>${rows.map((c) => {
          const location = [c.postal_code, c.city, c.country].filter(Boolean).join(" ");
          const contactSub = [c.email, c.phone].filter(Boolean).join(" · ");
          return `<tr style="cursor:pointer" data-action="edit-customer" data-id="${escapeHTML(c.id)}">
            <td>
              <strong>${escapeHTML(c.name || "")}</strong>
              ${c.vat_id ? `<div class="sku-label">VAT: ${escapeHTML(c.vat_id)}</div>` : ""}
            </td>
            <td>
              ${escapeHTML(c.contact_name || "—")}
              ${contactSub ? `<div class="sku-label">${escapeHTML(contactSub)}</div>` : ""}
            </td>
            <td>
              ${escapeHTML(location || "—")}
              ${c.street ? `<div class="sku-label">${escapeHTML(c.street)}</div>` : ""}
            </td>
            <td><span class="badge">${Number(c.event_count || 0)}</span></td>
            <td>
              <div class="table-actions">
                <button type="button" class="button button-secondary button-small" data-action="edit-customer" data-id="${escapeHTML(c.id)}">Edit</button>
                <button type="button" class="delete-button" aria-label="Remove customer ${escapeHTML(c.name || "")}" data-action="delete-customer" data-id="${escapeHTML(c.id)}">Remove</button>
              </div>
            </td>
          </tr>`;
        }).join("")}</tbody></table></div>`
      : emptyState(
          query ? "No matching customers" : "No customers yet",
          query ? "Try another search or add a customer." : "Add a customer to link events and prefill documents.",
          "New customer",
          "add-customer"
        )}
  </section>`;
}

function openCustomerModal(existing = null, options = null) {
  const onCreated = typeof options === "function" ? options : options?.onCreated;
  const selectedCountry = existing ? (existing.country || "Germany") : "Germany";

  openModal(
    existing ? "Edit customer" : "New customer",
    existing ? "Update contact and billing details." : "Add a customer to your database.",
    `<div class="form-grid">
      ${field("Name / company", "name", "text", true, "e.g. Klangwerk GmbH", true, existing?.name || "")}
      ${field("Contact person", "contact_name", "text", false, "e.g. Alex Meyer", false, existing?.contact_name || "")}
      ${field("Email", "email", "email", false, "booking@example.com", false, existing?.email || "")}
      ${field("Phone", "phone", "text", false, "+49 ...", false, existing?.phone || "")}
      ${field("Street", "street", "text", false, "Musterstraße 1", false, existing?.street || "")}
      ${field("Postal code", "postal_code", "text", false, "71139", false, existing?.postal_code || "")}
      ${field("City", "city", "text", false, "Berlin", false, existing?.city || "")}
      ${renderCountryField(selectedCountry)}
      ${field("VAT ID", "vat_id", "text", false, "DE123456789", false, existing?.vat_id || "")}
      ${field("Notes", "notes", "text", false, "Internal notes", false, existing?.notes || "")}
    </div>`,
    existing ? "Save changes" : "Create customer",
    async (event) => {
      event.preventDefault();
      const raw = Object.fromEntries(new FormData(event.currentTarget));
      const payload = {
        name: (raw.name || "").trim(),
        contact_name: (raw.contact_name || "").trim(),
        email: (raw.email || "").trim(),
        phone: (raw.phone || "").trim(),
        street: (raw.street || "").trim(),
        postal_code: (raw.postal_code || "").trim(),
        city: (raw.city || "").trim(),
        country: (raw.country || "Germany").trim(),
        vat_id: (raw.vat_id || "").trim(),
        notes: (raw.notes || "").trim(),
      };
      try {
        if (existing) {
          await api(`/api/customers/${encodeURIComponent(existing.id)}`, {
            method: "PUT",
            body: JSON.stringify(payload),
          });
          toast("Customer updated");
          closeModal();
          await renderPage();
        } else {
          const created = await api("/api/customers", {
            method: "POST",
            body: JSON.stringify(payload),
          });
          toast("Customer created");
          if (created && created.id && Array.isArray(state.customers)) {
            const exists = state.customers.some((c) => String(c.id) === String(created.id));
            if (!exists) state.customers.push(created);
          }
          closeModal();

          if (typeof onCreated === "function") {
            await onCreated(created);
            return;
          }

          await renderPage();
          if (created && created.id && typeof openEventModal === "function") {
            openModal(
              "Create event for customer?",
              "You can start planning right away or close this dialog.",
              `<p style="margin:0">Do you want to create a new event for <strong>${escapeHTML(created.name || payload.name)}</strong>?</p>`,
              "Create event",
              (evt) => {
                evt.preventDefault();
                closeModal();
                openEventModal(created.id);
              }
            );
          }
        }
        if (typeof loadCommon === "function") await loadCommon();
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );
}

function deleteCustomer(customerID) {
  const customers = Array.isArray(state.customers) ? state.customers : [];
  const customer = customers.find((item) => String(item.id) === String(customerID));
  const name = customer?.name || "this customer";

  if (typeof confirmDeleteModal === "function") {
    return confirmDeleteModal(
      "Delete customer",
      `Delete "${name}"?`,
      `/api/customers/${encodeURIComponent(customerID)}`,
      "Customer removed",
      "Linked events and documents will be kept and unlinked."
    );
  }

  openModal(
    "Delete customer",
    "This action cannot be undone.",
    `<p style="margin:0">Delete "${escapeHTML(name)}"?</p><p class="muted" style="margin:8px 0 0;font-size:12px">Note: Linked events and documents will be kept and unlinked.</p>`,
    "Remove",
    async (event) => {
      event.preventDefault();
      try {
        await api(`/api/customers/${encodeURIComponent(customerID)}`, { method: "DELETE" });
        closeModal();
        toast("Customer removed");
        if (typeof loadCommon === "function") await loadCommon();
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );
}

document.addEventListener("click", (event) => {
  const removeBtn = event.target.closest?.('[data-action="delete-customer"]');
  if (removeBtn) {
    event.preventDefault();
    event.stopPropagation();
    const id = removeBtn.dataset.id;
    if (id) deleteCustomer(id);
    return;
  }

  const editTrigger = event.target.closest?.('[data-action="edit-customer"]');
  if (editTrigger) {
    event.preventDefault();
    event.stopPropagation();
    const id = editTrigger.dataset.id;
    const customer = (state.customers || []).find((c) => String(c.id) === String(id));
    if (customer) openCustomerModal(customer);
    return;
  }

  const addTrigger = event.target.closest?.('[data-action="add-customer"]');
  if (addTrigger) {
    event.preventDefault();
    openCustomerModal(null);
  }
}, true);

document.addEventListener("input", (event) => {
  const input = event.target.closest?.('[data-action="set-customer-filter"]');
  if (!input) return;
  state.customerFilter = input.value;
  renderCustomers();
});