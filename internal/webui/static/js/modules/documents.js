function readCookie(name) {
  const match = document.cookie.match(new RegExp(`(?:^|; )${name}=([^;]*)`));
  return match ? decodeURIComponent(match[1]) : "";
}

function renderDocuments() {
  if (!state.documentGroupBy) {
    const saved = readCookie("eventkit_doc_group_by");
    state.documentGroupBy = ["none", "customer", "event", "issue_date"].includes(saved) ? saved : "none";
  }
  const groupBy = state.documentGroupBy;
  const query = (state.filter || "").toLowerCase();
  const filtered = state.documents.filter((doc) => {
    const linkedEvent = state.events.find((event) => event.id === doc.event_id);
    const haystack = `${doc.number} ${doc.customer_name} ${doc.kind} ${linkedEvent?.name || ""}`.toLowerCase();
    return haystack.includes(query);
  });

  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">Your documents</div>
        <div class="panel-subtitle">Create quotes and invoices, then download their UBL XML</div>
      </div>
      <div class="section-tools">
        <select id="doc-group-by" class="search-box" style="flex:0 0 auto;min-width:140px" aria-label="Group by">
          <option value="none"${groupBy === "none" ? " selected" : ""}>Don't group</option>
          <option value="customer"${groupBy === "customer" ? " selected" : ""}>Customer</option>
          <option value="event"${groupBy === "event" ? " selected" : ""}>Event</option>
          <option value="issue_date"${groupBy === "issue_date" ? " selected" : ""}>Issue date</option>
        </select>
        <input class="search-box" placeholder="⌕  Search documents..." value="${escapeHTML(state.filter)}" data-action="set-filter">
      </div>
    </div>
    ${groupedDocumentTable(filtered, groupBy)}
  </section>
  <p class="doc-disclaimer"></p>`;

  const groupSelect = $("#doc-group-by");
  if (groupSelect) {
    groupSelect.addEventListener("change", () => {
      state.documentGroupBy = groupSelect.value;
      document.cookie = `eventkit_doc_group_by=${encodeURIComponent(groupSelect.value)}; max-age=31536000; path=/; SameSite=Lax`;
      renderDocuments();
    });
  }
}

function groupedDocumentTable(documents, groupBy) {
  if (!documents.length || groupBy === "none") return documentTable(documents);
  const groups = new Map();
  for (const doc of documents) {
    let key = "";
    if (groupBy === "customer") {
      key = doc.customer_name || "Unknown customer";
    } else if (groupBy === "event") {
      const linkedEvent = state.events.find((event) => event.id === doc.event_id);
      key = linkedEvent ? linkedEvent.name : "No event";
    } else if (groupBy === "issue_date") {
      key = doc.issue_date ? shortDate(doc.issue_date) : "No date";
    }
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(doc);
  }
  return [...groups.entries()].map(([label, docs]) => `
    <div style="border-top:1px solid var(--border)">
      <div style="padding:10px 16px;background:#f8f9fb;font-size:12px;font-weight:700;color:#44536a;display:flex;justify-content:space-between;align-items:center">
        <span>${escapeHTML(label)}</span>
        <span class="badge">${docs.length}</span>
      </div>
      ${documentTable(docs)}
    </div>
  `).join("");
}

function documentTable(documents) {
  if (!documents.length) return emptyState("No documents yet", "Create a quote or invoice for your next event.", "Create a quote", "add-quote");
  return `<div class="table-wrap"><table class="documents-table"><thead><tr><th>Document</th><th>Customer</th><th>Issue date</th><th>Due date</th><th>Total</th><th>Status</th><th></th></tr></thead><tbody>${documents.map((doc) => {
    const linkedEvent = state.events.find((event) => event.id === doc.event_id);
    return `<tr><td data-label="Document"><span class="doc-number">${escapeHTML(doc.number)}</span></td><td data-label="Customer">${escapeHTML(doc.customer_name)}${linkedEvent ? `<span class="sku-label">Event: ${escapeHTML(linkedEvent.name)}</span>` : ""}</td><td data-label="Issue date">${shortDate(doc.issue_date)}</td><td data-label="Due date">${doc.due_date ? shortDate(doc.due_date) : "—"}</td><td data-label="Total">${money(doc.gross_cents, doc.currency)}</td><td data-label="Status"><span class="badge ${doc.kind}">${doc.kind === "quote" ? "Open quote" : "Invoice"}</span></td><td class="doc-actions-cell"><div class="table-actions"><a class="button button-secondary button-small" href="/api/documents/${escapeHTML(doc.id)}/pdf" download>PDF</a><a class="button button-secondary button-small" href="/api/documents/${escapeHTML(doc.id)}/ubl.xml" download>E-Invoice</a><button type="button" class="delete-button" aria-label="Remove ${escapeHTML(doc.kind)} ${escapeHTML(doc.number)}" data-action="delete-document" data-id="${escapeHTML(doc.id)}">Remove</button></div></td></tr>`;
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
  const title = document?.kind === "quote" ? "Delete quote" : "Delete invoice";
  confirmDeleteModal(
    title,
    `Permanently delete ${label} and its line items?`,
    `/api/documents/${documentID}`,
    "Document removed"
  );
}

async function openDocumentTextSettingsModal() {
  if (state.currentUser?.role !== "admin") {
    toast("Admin access required", true);
    return;
  }
  let settings = {};
  try {
    settings = await api("/api/settings");
  } catch (error) {
    if (error?.status !== 404) {
      toast(error.message || "Could not load settings", true);
      return;
    }
  }
  const org = settings.organization || {};
  const billing = settings.billing || {};
  const initialLang = billing.language === "en" ? "en" : "de";

  const defaults = {
    quote_intro_de: "vielen Dank für Ihre Anfrage. Für Ihre Veranstaltung biete ich Ihnen wie folgt an:",
    quote_outro_de: "Wir freuen uns auf Ihren Auftrag und sichern Ihnen eine motivierte, pünktliche und sorgfältige Durchführung zu. Sollte dieses Angebot Ihren Vorstellungen entsprechen, senden Sie uns als Auftrag bitte dieses Angebot unterschrieben per Post oder E-Mail zurück.",
    quote_intro_en: "thank you for your inquiry. For your event, we are pleased to offer the following:",
    quote_outro_en: "We look forward to your reply. Please do not hesitate to contact us if you have any questions.",
    invoice_intro_de: "für die erbrachten Leistungen berechnen wir Ihnen wie folgt:",
    invoice_outro_de: "Bitte überweisen Sie den Betrag unter Angabe der Rechnungsnummer auf das unten genannte Konto. Vielen Dank für Ihren Auftrag!",
    invoice_intro_en: "please find below our invoice for the services provided:",
    invoice_outro_en: "Please transfer the amount quoting the invoice number to the bank account listed below. Thank you for your business!"
  };

  const val = (key) => escapeHTML((billing[key] || "").trim() || defaults[key]);

  const body = `<div style="display:flex;flex-direction:column;gap:16px">
    <label class="field" style="margin:0">
      <span>Edit texts for language</span>
      <select id="doc-text-lang" class="form-control">
        <option value="de"${initialLang === "de" ? " selected" : ""}>Deutsch</option>
        <option value="en"${initialLang === "en" ? " selected" : ""}>English</option>
      </select>
    </label>

    <div id="doc-text-group-de" style="display:flex;flex-direction:column;gap:12px"${initialLang !== "de" ? " hidden" : ""}>
      <strong style="font-size:13px;color:var(--ink,#1d2b3e);border-bottom:1px solid var(--border,#e4e9ef);padding-bottom:6px">Angebot (DE)</strong>
      <label class="field">
        <span>Einleitungstext — nach „Sehr geehrte Damen und Herren,“</span>
        <textarea name="quote_intro_de" class="form-control" rows="3">${val("quote_intro_de")}</textarea>
      </label>
      <label class="field">
        <span>Schlusstext — vor „Annahme des Angebots“</span>
        <textarea name="quote_outro_de" class="form-control" rows="3">${val("quote_outro_de")}</textarea>
      </label>

      <strong style="font-size:13px;color:var(--ink,#1d2b3e);border-bottom:1px solid var(--border,#e4e9ef);padding-bottom:6px;margin-top:6px">Rechnung (DE)</strong>
      <label class="field">
        <span>Einleitungstext — nach „Sehr geehrte Damen und Herren,“</span>
        <textarea name="invoice_intro_de" class="form-control" rows="3">${val("invoice_intro_de")}</textarea>
      </label>
      <label class="field">
        <span>Schlusstext — vor „Bankverbindung“</span>
        <textarea name="invoice_outro_de" class="form-control" rows="3">${val("invoice_outro_de")}</textarea>
      </label>
    </div>

    <div id="doc-text-group-en" style="display:flex;flex-direction:column;gap:12px"${initialLang !== "en" ? " hidden" : ""}>
      <strong style="font-size:13px;color:var(--ink,#1d2b3e);border-bottom:1px solid var(--border,#e4e9ef);padding-bottom:6px">Quote (EN)</strong>
      <label class="field">
        <span>Intro text — after "Dear Sir or Madam,"</span>
        <textarea name="quote_intro_en" class="form-control" rows="3">${val("quote_intro_en")}</textarea>
      </label>
      <label class="field">
        <span>Closing text — before "Acceptance of quote"</span>
        <textarea name="quote_outro_en" class="form-control" rows="3">${val("quote_outro_en")}</textarea>
      </label>

      <strong style="font-size:13px;color:var(--ink,#1d2b3e);border-bottom:1px solid var(--border,#e4e9ef);padding-bottom:6px;margin-top:6px">Invoice (EN)</strong>
      <label class="field">
        <span>Intro text — after "Dear Sir or Madam,"</span>
        <textarea name="invoice_intro_en" class="form-control" rows="3">${val("invoice_intro_en")}</textarea>
      </label>
      <label class="field">
        <span>Closing text — before "Payment details"</span>
        <textarea name="invoice_outro_en" class="form-control" rows="3">${val("invoice_outro_en")}</textarea>
      </label>
    </div>

    <div style="display:flex;justify-content:flex-start;padding-top:4px">
      <button type="button" id="doc-text-reset" class="button button-secondary">Reset to default</button>
    </div>
  </div>`;

  openModal("Document text settings", "Custom intro and closing texts for quotes and invoices.", body, "Save texts", async (event) => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    const payload = {
      organization: org,
      billing: {
        ...billing,
        quote_intro_de: (data.quote_intro_de || "").trim(),
        quote_outro_de: (data.quote_outro_de || "").trim(),
        quote_intro_en: (data.quote_intro_en || "").trim(),
        quote_outro_en: (data.quote_outro_en || "").trim(),
        invoice_intro_de: (data.invoice_intro_de || "").trim(),
        invoice_outro_de: (data.invoice_outro_de || "").trim(),
        invoice_intro_en: (data.invoice_intro_en || "").trim(),
        invoice_outro_en: (data.invoice_outro_en || "").trim()
      }
    };
    try {
      await api("/api/settings", { method: "PUT", body: JSON.stringify(payload) });
      closeModal();
      toast("Document texts saved");
    } catch (error) {
      toast(error.message, true);
    }
  });

  const langSelect = $("#doc-text-lang");
  const groupDE = $("#doc-text-group-de");
  const groupEN = $("#doc-text-group-en");
  if (langSelect && groupDE && groupEN) {
    langSelect.addEventListener("change", () => {
      const isEN = langSelect.value === "en";
      groupDE.hidden = isEN;
      groupDE.style.display = isEN ? "none" : "flex";
      groupEN.hidden = !isEN;
      groupEN.style.display = isEN ? "flex" : "none";
    });
    groupDE.style.display = initialLang === "en" ? "none" : "flex";
    groupEN.style.display = initialLang === "en" ? "flex" : "none";
  }

  const resetBtn = $("#doc-text-reset");
  if (resetBtn && langSelect) {
    resetBtn.addEventListener("click", () => {
      const lang = langSelect.value === "en" ? "en" : "de";
      for (const prefix of ["quote_intro_", "quote_outro_", "invoice_intro_", "invoice_outro_"]) {
        const key = prefix + lang;
        const el = document.querySelector(`[name="${key}"]`);
        if (el) el.value = defaults[key];
      }
      toast(`Reset ${lang.toUpperCase()} texts to default`);
    });
  }
}
