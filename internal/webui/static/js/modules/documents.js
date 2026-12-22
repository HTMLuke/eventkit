function renderDocuments() {
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header"><div><div class="panel-title">Your documents</div><div class="panel-subtitle">Create quotes and invoices, then download their UBL XML</div></div><div class="section-tools"><input class="search-box" placeholder="⌕  Search documents..." value="${escapeHTML(state.filter)}" data-action="set-filter"></div></div>
    ${documentTable(state.documents.filter((doc) => `${doc.number} ${doc.customer_name} ${doc.kind}`.toLowerCase().includes(state.filter.toLowerCase())))}
  </section>
  <p class="doc-disclaimer"></p>`;
}

function documentTable(documents) {
  if (!documents.length) return emptyState("No documents yet", "Create a quote or invoice for your next event.", "Create a quote", "add-quote");
  return `<div class="table-wrap"><table><thead><tr><th>Document</th><th>Customer</th><th>Issue date</th><th>Due date</th><th>Total</th><th>Status</th><th></th></tr></thead><tbody>${documents.map((doc) => {
    const linkedEvent = state.events.find((event) => event.id === doc.event_id);
    return `<tr><td><span class="doc-number">${escapeHTML(doc.number)}</span></td><td>${escapeHTML(doc.customer_name)}${linkedEvent ? `<span class="sku-label">Event: ${escapeHTML(linkedEvent.name)}</span>` : ""}</td><td>${shortDate(doc.issue_date)}</td><td>${doc.due_date ? shortDate(doc.due_date) : "—"}</td><td>${money(doc.gross_cents, doc.currency)}</td><td><span class="badge ${doc.kind}">${doc.kind === "quote" ? "Open quote" : "Invoice"}</span></td><td><div class="table-actions"><a class="button button-secondary button-small" href="/api/documents/${escapeHTML(doc.id)}/pdf" download>↓ PDF</a><a class="button button-secondary button-small" href="/api/documents/${escapeHTML(doc.id)}/ubl.xml" download>E-Invoice</a><button type="button" class="delete-button" aria-label="Remove ${escapeHTML(doc.kind)} ${escapeHTML(doc.number)}" data-action="delete-document" data-id="${escapeHTML(doc.id)}">Remove</button></div></td></tr>`;
  }).join("")}</tbody></table></div>`;
}

function addDocumentLine(line = {}) {
  const container = $("#document-lines");
  const row = document.createElement("div");
  row.className = "line-editor";
  row.innerHTML = `<div class="line-editor-head"><span>Line item</span><button type="button" class="remove-line" data-action="remove-line">Remove</button></div>
    <div class="line-editor-grid"><input class="form-control line-description" placeholder="Description" value="${escapeHTML(line.description || "")}" required><input class="form-control line-quantity" type="number" min="1" value="${Number(line.quantity) || 1}" title="Quantity" required><input class="form-control line-price" type="number" min="0" step="0.01" value="${((Number(line.unit_cents) || 0) / 100).toFixed(2)}" title="Unit price" required><input class="form-control line-tax" type="number" min="0" max="100" step="0.01" value="${Number.isFinite(line.tax_rate_bps) ? line.tax_rate_bps / 100 : 19}" title="VAT %" required><select class="form-control line-tag" title="Tag"><option value="">No tag</option>${state.tags.map((tag) => `<option value="${escapeHTML(tag.name)}" ${tag.name === line.tag ? "selected" : ""}>${escapeHTML(tag.name)}</option>`).join("")}</select></div>`;
  container.append(row);
}

function openDocumentModal(kind, options = {}) {
  const event = options.event;
  const dateLabel = kind === "quote" ? "Valid until" : "Due date";
  const body = `${event ? `<input type="hidden" name="event_id" value="${escapeHTML(event.id)}"><p class="event-invoice-note">${kind === "quote" ? "Quote" : "Invoice"} linked to <strong>${escapeHTML(event.name)}</strong>. Add the customer's billing address before saving.</p>` : ""}
  <div class="form-grid">
    ${field("Customer / company", "customer_name", "text", true, "", false, event?.customer_name || "")}
    <div class="field"><label for="customer_email">Email</label><input id="customer_email" name="customer_email" class="form-control" type="email"></div>
    ${field("Street and number", "street", "text", true, "Customer address", true)}
    ${field("Postal code", "postal_code", "text", true)}
    ${field("City", "city", "text", true)}
    ${field("Country code", "country_code", "text", true, "DE", false, "DE")}
    ${field("Currency", "currency", "text", true, "EUR", false, "EUR")}
    ${field(dateLabel, "due_date", "date", false)}
  </div><div class="line-editor-head" style="margin-top:19px"><strong>Items</strong><button type="button" class="text-button" data-action="add-document-line">＋ Add line</button></div><div id="document-lines"></div>`;
  openModal(event ? `New ${kind} for ${event.name}` : `New ${kind}`, "Add customer details and at least one line item.", body, `Create ${kind}`, async (event) => {
    event.preventDefault();
    const form = event.currentTarget;
    const data = Object.fromEntries(new FormData(form));
    const lines = [...$("#document-lines").querySelectorAll(".line-editor")].map((row) => ({
      description: row.querySelector(".line-description").value,
      tag: row.querySelector(".line-tag").value,
      quantity: Number(row.querySelector(".line-quantity").value),
      unit_cents: Math.round(Number(row.querySelector(".line-price").value) * 100),
      tax_rate_bps: Math.round(Number(row.querySelector(".line-tax").value) * 100)
    }));
    try {
      await api("/api/documents", { method: "POST", body: JSON.stringify({ kind, event_id: data.event_id || "", customer_name: data.customer_name, customer_email: data.customer_email, street: data.street, postal_code: data.postal_code, city: data.city, country_code: data.country_code, currency: data.currency, due_date: data.due_date, lines }) });
      closeModal();
      toast(`${kind === "quote" ? "Quote" : "Invoice"} created`);
      await renderPage();
    } catch (error) {
      toast(error.message, true);
    }
  });
  if (options.lines?.length) options.lines.forEach(addDocumentLine);
  else addDocumentLine();
}

function deleteDocument(documentID) {
  const document = state.documents.find((item) => item.id === documentID);
  const label = document ? `${document.kind} ${document.number}` : "this document";
  return removeRecord(
    `/api/documents/${documentID}`,
    `Permanently delete ${label} and its line items? This cannot be undone.`,
    "Document removed"
  );
}