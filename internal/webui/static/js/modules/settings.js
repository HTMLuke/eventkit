async function renderSettingsPage() {
  if (state.currentUser?.role !== "admin") {
    $("#content").innerHTML = `<section class="panel empty-state"><strong>Admin access required</strong>Only administrators can manage workspace settings.</section>`;
    return;
  }

  let settings = {};
  try {
    settings = await api("/api/settings");
  } catch (error) {
    if (error?.status !== 404) throw error;
  }

  const org = settings.organization || settings || {};
  const billing = settings.billing || settings || {};
  state.settings = { organization: org, billing };

  $("#content").innerHTML = `
    <section class="panel">
      <div class="panel-header">
        <div>
          <div class="panel-title">Organization</div>
          <div class="panel-subtitle">Shared company details used for PDFs, documents, and exports.</div>
        </div>
      </div>
      <div class="table-wrap">
        <table>
          <tbody>
            <tr><td><strong>Company / seller name</strong></td><td>${escapeHTML(org.name || "—")}</td></tr>
            <tr><td><strong>Address</strong></td><td>${escapeHTML([org.street, [org.postal_code, org.city].filter(Boolean).join(" "), org.country_code].filter(Boolean).join(", ") || "—")}</td></tr>
            <tr><td><strong>VAT ID</strong></td><td>${escapeHTML(org.vat_id || "—")}</td></tr>
            <tr><td><strong>Email / Phone</strong></td><td>${escapeHTML([org.email, org.phone].filter(Boolean).join(" · ") || "—")}</td></tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="panel" style="margin-top: 16px;">
      <div class="panel-header">
        <div>
          <div class="panel-title">Billing &amp; E-Invoice (EN 16931)</div>
          <div class="panel-subtitle">Defaults for payment details, electronic addresses, and VAT categories.</div>
        </div>
      </div>
      <div class="table-wrap">
        <table>
          <tbody>
            <tr><td><strong>Profile / Currency</strong></td><td>${escapeHTML(billing.profile || "en16931-ubl")} · ${escapeHTML(billing.default_currency || "EUR")}</td></tr>
            <tr><td><strong>Invoice language</strong></td><td>${billing.language === "en" ? "English" : "Deutsch"}</td></tr>
            <tr><td><strong>IBAN / BIC</strong></td><td>${escapeHTML([billing.iban, billing.bic].filter(Boolean).join(" · ") || "—")}</td></tr>
            <tr><td><strong>Endpoint ID / Scheme</strong></td><td>${escapeHTML([billing.endpoint_id, billing.endpoint_scheme].filter(Boolean).join(" · ") || "—")}</td></tr>
            <tr><td><strong>0% VAT category</strong></td><td>${escapeHTML(billing.zero_tax_category || "Z")}${billing.tax_exemption_reason ? ` · ${escapeHTML(billing.tax_exemption_reason)}` : ""}</td></tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="panel" style="margin-top: 16px;">
      <div class="panel-header">
        <div>
          <div class="panel-title">Global settings</div>
          <div class="panel-subtitle">Display defaults for dates and times across the workspace.</div>
        </div>
      </div>
      <div class="table-wrap">
        <table>
          <tbody>
            <tr><td><strong>Date format</strong></td><td>${escapeHTML((billing.date_format || "dd/mm/yyyy").toUpperCase())}</td></tr>
            <tr><td><strong>Default staff hourly rate</strong></td><td>${money(billing.default_staff_hourly_rate_cents || 0, billing.default_currency || "EUR")} / h</td></tr>
          </tbody>
        </table>
      </div>
    </section>
  `;
}

function openSettingsModal() {
  if (state.currentUser?.role !== "admin") return;
  const org = state.settings?.organization || {};
  const billing = state.settings?.billing || {};

  const body = `<div class="form-grid">
    ${field("Company / seller name", "org_name", "text", true, "Eventkit GmbH", true, org.name || "")}
    ${field("Street and number", "org_street", "text", true, "Musterstraße 1", true, org.street || "")}
    ${field("Postal code", "org_postal_code", "text", true, "70173", false, org.postal_code || "")}
    ${field("City", "org_city", "text", true, "Stuttgart", false, org.city || "")}
    ${field("Country code", "org_country_code", "text", true, "DE", false, org.country_code || "DE")}
    ${field("VAT ID", "org_vat_id", "text", false, "DE123456789", false, org.vat_id || "")}
    ${field("Email", "org_email", "email", false, "billing@example.com", false, org.email || "")}
    ${field("Phone", "org_phone", "tel", false, "+49 711 000000", false, org.phone || "")}
    ${field("Default IBAN", "billing_iban", "text", false, "DE89 3704 0044 0532 0130 00", true, billing.iban || "")}
    ${field("Default BIC", "billing_bic", "text", false, "COBADEFFXXX", false, billing.bic || "")}
    ${field("Endpoint ID", "billing_endpoint_id", "text", false, "billing@example.com", false, billing.endpoint_id || "")}
    ${field("Endpoint scheme", "billing_endpoint_scheme", "text", false, "EM", false, billing.endpoint_scheme || "EM")}
    ${field("Default currency", "billing_default_currency", "text", true, "EUR", false, billing.default_currency || "EUR")}
    <label class="field">
      <span>Invoice language</span>
      <select name="billing_language" class="form-control" required>
        <option value="de"${(billing.language || "de") === "de" ? " selected" : ""}>Deutsch</option>
        <option value="en"${billing.language === "en" ? " selected" : ""}>English</option>
      </select>
    </label>
    <label class="field">
      <span>Date format (global)</span>
      <select name="billing_date_format" class="form-control" required>
        <option value="dd/mm/yyyy"${(billing.date_format || "dd/mm/yyyy") === "dd/mm/yyyy" ? " selected" : ""}>DD/MM/YYYY (28/12/2026)</option>
        <option value="dd.mm.yyyy"${billing.date_format === "dd.mm.yyyy" ? " selected" : ""}>DD.MM.YYYY (28.12.2026)</option>
        <option value="mm/dd/yyyy"${billing.date_format === "mm/dd/yyyy" ? " selected" : ""}>MM/DD/YYYY (12/28/2026)</option>
        <option value="yyyy-mm-dd"${billing.date_format === "yyyy-mm-dd" ? " selected" : ""}>YYYY-MM-DD (2026-12-28)</option>
      </select>
    </label>
    ${field("Default staff hourly rate (€ / h)", "billing_default_staff_hourly_rate", "number", false, "0", false, String((billing.default_staff_hourly_rate_cents || 0) / 100))}
    <label class="field">
      <span>0% VAT category</span>
      <select name="billing_zero_tax_category" class="form-control" required>
        <option value="NONE"${(billing.zero_tax_category || "Z") === "NONE" ? " selected" : ""}>None — Standard 19% VAT</option>
        <option value="Z"${(billing.zero_tax_category || "Z") === "Z" ? " selected" : ""}>Z — Zero-rated (0%)</option>
        <option value="E"${billing.zero_tax_category === "E" ? " selected" : ""}>E — Exempt from tax</option>
        <option value="AE"${billing.zero_tax_category === "AE" ? " selected" : ""}>AE — Reverse charge</option>
        <option value="K"${billing.zero_tax_category === "K" ? " selected" : ""}>K — Intra-Community supply</option>
      </select>
    </label>
    ${field("Tax exemption reason", "billing_tax_exemption_reason", "text", false, "Optional code or note", true, billing.tax_exemption_reason || "")}
  </div>`;

  openModal("Edit workspace settings", "Used for PDFs, documents, and EN 16931 / UBL exports.", body, "Save settings", async (event) => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    const payload = {
      organization: {
        name: (data.org_name || "").trim(),
        street: (data.org_street || "").trim(),
        postal_code: (data.org_postal_code || "").trim(),
        city: (data.org_city || "").trim(),
        country_code: (data.org_country_code || "DE").trim().toUpperCase(),
        vat_id: (data.org_vat_id || "").trim(),
        email: (data.org_email || "").trim(),
        phone: (data.org_phone || "").trim()
      },
      billing: {
        profile: billing.profile || "en16931-ubl",
        default_currency: (data.billing_default_currency || "EUR").trim().toUpperCase(),
        language: (data.billing_language || "de").trim().toLowerCase(),
        date_format: (data.billing_date_format || "dd/mm/yyyy").trim().toLowerCase(),
        default_staff_hourly_rate_cents: Math.round((Number(data.billing_default_staff_hourly_rate || 0) || 0) * 100),
        iban: (data.billing_iban || "").trim(),
        bic: (data.billing_bic || "").trim().toUpperCase(),
        endpoint_id: (data.billing_endpoint_id || "").trim(),
        endpoint_scheme: (data.billing_endpoint_scheme || "EM").trim().toUpperCase(),
        zero_tax_category: (data.billing_zero_tax_category || "Z").trim().toUpperCase(),
        tax_exemption_reason: (data.billing_tax_exemption_reason || "").trim(),
        quote_intro_de: billing.quote_intro_de || "",
        quote_outro_de: billing.quote_outro_de || "",
        quote_intro_en: billing.quote_intro_en || "",
        quote_outro_en: billing.quote_outro_en || "",
        invoice_intro_de: billing.invoice_intro_de || "",
        invoice_outro_de: billing.invoice_outro_de || "",
        invoice_intro_en: billing.invoice_intro_en || "",
        invoice_outro_en: billing.invoice_outro_en || ""
      }
    };
    try {
      await api("/api/settings", { method: "PUT", body: JSON.stringify(payload) });
      closeModal();
      toast("Workspace settings saved");
      await renderPage();
    } catch (error) {
      toast(error.message, true);
    }
  });
}