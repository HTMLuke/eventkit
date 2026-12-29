function renderCases() {
  const query = (state.filter || "").trim().toLowerCase();
  let rows = state.cases.filter((c) =>
    !query || `#${c.number} ${c.name || ""} ${c.tag || ""}`.toLowerCase().includes(query)
  );
  if (state.caseTagFilter === "__sort__") {
    rows = [...rows].sort((a, b) => (a.tag || "Untagged").localeCompare(b.tag || "Untagged"));
  } else if (state.caseTagFilter) {
    rows = rows.filter((c) => (c.tag || "Untagged") === state.caseTagFilter);
  }

  const tagOptions = [
    `<option value="">All tags</option>`,
    `<option value="__sort__"${state.caseTagFilter === "__sort__" ? " selected" : ""}>Sort by tag (A–Z)</option>`,
    ...state.tags.map((t) =>
      `<option value="${escapeHTML(t.name)}"${state.caseTagFilter === t.name ? " selected" : ""}>Tag: ${escapeHTML(t.name)}</option>`
    )
  ].join("");

  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">Cases <span class="nav-count">(${state.cases.length})</span></div>
        <div class="panel-subtitle">${state.cases.length} case${state.cases.length === 1 ? "" : "s"} · click a case to manage its materials</div>
      </div>
      <div class="section-tools">
        <select class="search-box" data-action="set-case-tag-filter" aria-label="Filter or sort cases by tag">${tagOptions}</select>
        <input class="search-box" placeholder="⌕  Search cases..." value="${escapeHTML(state.filter || "")}" data-action="set-filter">
      </div>
    </div>
    ${rows.length
      ? `<div class="table-wrap"><table><thead><tr><th>Case #</th><th>Name</th><th>Tag</th><th></th></tr></thead><tbody>${rows.map((c) => `<tr style="cursor:pointer" data-action="open-case" data-id="${escapeHTML(c.id)}"><td><strong>#${escapeHTML(c.number)}</strong></td><td>${c.name ? escapeHTML(c.name) : `<span class="muted">Unnamed</span>`}</td><td>${c.tag ? escapeHTML(c.tag) : `<span class="muted">Untagged</span>`}</td><td><div class="table-actions"><button type="button" class="button button-secondary button-small" data-action="edit-case" data-id="${escapeHTML(c.id)}">Edit</button><button type="button" class="delete-button" aria-label="Remove case ${escapeHTML(c.number)}" data-action="delete-case" data-id="${escapeHTML(c.id)}">Remove</button></div></td></tr>`).join("")}</tbody></table></div>`
      : emptyState(
          query || state.caseTagFilter ? "No matching cases" : "No cases yet",
          query || state.caseTagFilter ? "Try another search, filter, or create a case." : "Create a case to get a randomly generated 6-digit ID.",
          "New case",
          "add-case"
        )}
  </section>`;
}

async function renderCaseDetail() {
  const c = state.selectedCase;
  const items = await api(`/api/cases/${c.id}/materials`);
  $("#page-heading").textContent = "";
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">Case #${escapeHTML(c.number)}${c.name ? ` · ${escapeHTML(c.name)}` : ""}${c.tag ? ` <span class="badge">${escapeHTML(c.tag)}</span>` : ""}</div>
        <div class="panel-subtitle">${items.length} material${items.length === 1 ? "" : "s"} stored in this case</div>
      </div>
      <div class="section-tools">
        <button type="button" class="button button-secondary" data-action="close-case">← Back to cases</button>
      </div>
    </div>
    <div class="case-detail-grid">
      <div class="case-panel-box">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px">
          <strong>Available materials</strong>
        </div>
        <input id="case-material-search" class="search-box" style="width:100%;margin-bottom:10px" placeholder="⌕  Search materials..." value="${escapeHTML(state.caseMaterialSearch)}">
        <div id="case-material-picker" style="max-height:340px;overflow-y:auto;display:flex;flex-direction:column;gap:8px"></div>
        <label style="display:flex;align-items:center;gap:8px;margin-top:12px;font-size:13px;cursor:pointer">
          <input id="case-show-assigned" type="checkbox"${state.caseShowAssigned ? " checked" : ""}>
          <span>Show materials already in another case</span>
        </label>
      </div>
      <div style="border:1px solid var(--border);border-radius:10px;padding:14px">
        <strong style="display:block;margin-bottom:10px">In this case (${items.length})</strong>
        ${items.length ? `<div class="table-wrap"><table><thead><tr><th>Material</th><th>Qty</th><th></th></tr></thead><tbody>${items.map((item) => `<tr style="cursor:pointer${state.selectedCaseMaterialID === item.material_id ? ";background:var(--surface-hover, rgba(0,0,0,0.04))" : ""}" data-action="select-case-material" data-material-id="${escapeHTML(item.material_id)}"><td>${escapeHTML(item.material_name)}</td><td>${item.quantity}</td><td><div class="table-actions"><button type="button" class="delete-button" data-action="remove-case-material" data-line-id="${escapeHTML(item.id)}">Remove</button></div></td></tr>`).join("")}</tbody></table></div>` : `<div style="padding:24px;text-align:center" class="muted">No materials in this case yet.</div>`}
        ${renderSelectedCaseMaterialInfo()}
      </div>
    </div>
  </section>`;

  const renderPicker = () => {
    const query = state.caseMaterialSearch.trim().toLowerCase();
    const hasQuery = query.length > 0;
    const list = state.materials.filter((m) => {
      const matches = !hasQuery || `${m.name} ${m.sku} ${m.tag || ""}`.toLowerCase().includes(query);
      if (!matches) return false;
      const inThisCase = (m.cases || []).find((existing) => existing.id === c.id)?.quantity || 0;
      const maxAdd = Math.max(0, m.total_quantity - inThisCase);
      const unassigned = unassignedStock(m);
      const otherCases = (m.cases || []).filter((existing) => existing.id !== c.id);

      if (maxAdd <= 0) {
        return hasQuery;
      }
      if (unassigned <= 0 && otherCases.length === 0) return false;
      if (unassigned <= 0 && !state.caseShowAssigned && !hasQuery) return false;
      return true;
    });
    const picker = $("#case-material-picker");
    if (!list.length) {
      picker.innerHTML = `<div class="muted" style="padding:16px;text-align:center">No matching materials.</div>`;
      return;
    }
    picker.innerHTML = list.map((m) => {
      const unassigned = unassignedStock(m);
      const inThisCase = (m.cases || []).find((existing) => existing.id === c.id)?.quantity || 0;
      const maxAdd = Math.max(0, m.total_quantity - inThisCase);
      const isMaxedOut = maxAdd <= 0;
      const otherCases = (m.cases || []).filter((existing) => existing.id !== c.id);
      const badges = otherCases.map((other) => `<span class="badge">In #${escapeHTML(other.number)} (${other.quantity})</span>`).join(" ");
      return `<div class="case-picker-row"${isMaxedOut ? ` style="opacity:0.65"` : ""}>
        <div style="min-width:0;flex:1">
          <div style="font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${escapeHTML(m.name)}</div>
          <div style="font-size:12px;display:flex;gap:6px;align-items:center;flex-wrap:wrap"><span class="muted">${escapeHTML(m.sku)} · ${unassigned} in single storage</span>${isMaxedOut ? `<span class="badge">Added (${inThisCase})</span>` : ""}${badges}</div>
        </div>
        <div class="case-picker-controls">
          ${isMaxedOut
            ? `<button type="button" class="button button-secondary button-small" disabled aria-disabled="true">Unavailable</button>`
            : `<input type="number" min="1" max="${maxAdd}" value="1" data-qty-for="${escapeHTML(m.id)}" style="width:64px;padding:4px 6px">
               <button type="button" class="button button-primary button-small" data-action="quick-add-case-material" data-id="${escapeHTML(m.id)}">Add</button>`
          }
        </div>
      </div>`;
    }).join("");
    picker.querySelectorAll("[data-qty-for]").forEach((input) => {
      input.addEventListener("input", () => {
        const max = Number(input.max || 0);
        if (Number(input.value) > max) input.value = max;
        if (Number(input.value) < 1 && max >= 1) input.value = 1;
      });
    });
  };

  renderPicker();
  $("#case-material-search").addEventListener("input", (event) => {
    state.caseMaterialSearch = event.target.value;
    renderPicker();
  });
  $("#case-show-assigned").addEventListener("change", (event) => {
    state.caseShowAssigned = event.target.checked;
    document.cookie = `eventkit_case_show_assigned=${state.caseShowAssigned ? "true" : "false"}; Path=/; Max-Age=31536000; SameSite=Strict`;
    renderPicker();
  });
}

function openCaseModal(existing) {
  const tagOptions = [
    `<option value="">No tag</option>`,
    ...state.tags.map((tag) =>
      `<option value="${escapeHTML(tag.id)}"${existing && tag.id === existing.tag_id ? " selected" : ""}>${escapeHTML(tag.name)}</option>`
    )
  ].join("");

  openModal(
    existing ? `Edit case ${existing.number}` : "New case",
    existing ? "Update the name or tag for this case." : "A unique 6-digit case number will be generated automatically.",
    `<div class="form-grid">
      ${field("Name (optional)", "name", "text", false, "e.g. FOH Rack, Cable Box A", true, existing ? existing.name || "" : "")}
      <div class="field full">
        <label for="case_tag_id">Tag</label>
        <select id="case_tag_id" name="tag_id" class="form-control">${tagOptions}</select>
      </div>
    </div>`,
    existing ? "Save" : "Generate case",
    async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(event.currentTarget));
      const payload = { name: data.name, tag_id: data.tag_id || null };
      try {
        if (existing) {
          await api(`/api/cases/${existing.id}`, { method: "PUT", body: JSON.stringify(payload) });
          toast("Case updated");
        } else {
          await api("/api/cases", { method: "POST", body: JSON.stringify(payload) });
          toast("Case created");
        }
        closeModal();
        await loadCommon();
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );
}

async function deleteCase(id) {
  await api(`/api/cases/${id}`, { method: "DELETE" });
  await loadCommon();
  await renderPage();
}

async function removeCaseMaterial(lineID) {
  if (!state.selectedCase || !lineID) return;
  try {
    await api(`/api/cases/${state.selectedCase.id}/materials/${lineID}`, { method: "DELETE" });
    toast("Material removed from case");
    await loadCommon();
    await renderPage();
  } catch (error) {
    toast(error.message, true);
  }
}

function openAddCaseMaterialModal() {
  const c = state.selectedCase;
  if (!c) return;
  const options = state.materials.map((m) => {
    const loc = (m.cases && m.cases.length) ? `Case #${m.cases[0].number}` : "Single storage";
    return `<option value="${escapeHTML(m.id)}">${escapeHTML(m.name)} (${escapeHTML(m.sku)}) — ${escapeHTML(loc)}</option>`;
  }).join("");
  openModal(
    `Add material to Case #${c.number}`,
    "Select a material from single storage or another case.",
    `<div class="form-grid">
      <div class="field full"><label>Material<select name="material_id" required>${options}</select></label></div>
      ${field("Quantity", "quantity", "number", true, "1", false, "1")}
    </div>`,
    "Add to case",
    async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(event.currentTarget));
      const material = state.materials.find((m) => m.id === data.material_id);
      const quantity = Number(data.quantity);
      const otherCase = material?.cases?.find((existing) => existing.id !== c.id);
      if (otherCase) {
        openMoveCaseMaterialModal(material, otherCase, quantity);
        return;
      }
      await postCaseMaterial(c.id, { material_id: data.material_id, quantity, transfers: [] }, "Material added to case");
    }
  );
}

function openMoveCaseMaterialModal(material, fromCase, quantity) {
  const target = state.selectedCase;
  const fromLabel = `#${fromCase.number}${fromCase.name ? ` (${fromCase.name})` : ""}`;
  const toLabel = `#${target.number}${target.name ? ` (${target.name})` : ""}`;
  openModal(
    "Move material?",
    `${material.name} is currently in Case ${fromLabel}.`,
    `<p style="margin:0">Do you want to move <strong>${escapeHTML(material.name)}</strong> from Case ${escapeHTML(fromLabel)} to Case ${escapeHTML(toLabel)}?</p>`,
    "Move to this case",
    async (event) => {
      event.preventDefault();
      await postCaseMaterial(target.id, {
        material_id: material.id,
        quantity,
        transfers: [{ case_id: fromCase.id, quantity }]
      }, `Moved ${material.name} to Case #${target.number}`);
    }
  );
}

function unassignedStock(material) {
  const inCases = (material.cases || []).reduce((sum, c) => sum + (c.quantity || 0), 0);
  return Math.max(0, material.total_quantity - inCases);
}

function renderSelectedCaseMaterialInfo() {
  if (!state.selectedCaseMaterialID) return "";
  const m = state.materials.find((item) => item.id === state.selectedCaseMaterialID);
  if (!m) return "";
  return `<div style="margin-top:14px;padding:12px;border:1px solid var(--border);border-radius:8px;background:var(--surface-subtle, rgba(0,0,0,0.02))">
    <div style="font-weight:600;margin-bottom:4px">${escapeHTML(m.name)}</div>
    <div class="case-material-info-grid">
      <span><span class="muted">SKU:</span> ${escapeHTML(m.sku)}</span>
      <span><span class="muted">Tag:</span> ${escapeHTML(m.tag || "Untagged")}</span>
      <span><span class="muted">Available now:</span> ${m.available_now} / ${m.total_quantity}</span>
      <span><span class="muted">Single storage:</span> ${unassignedStock(m)}</span>
      <span><span class="muted">Daily rate:</span> ${money(m.daily_rate_cents)}</span>
    </div>
  </div>`;
}

async function quickAddCaseMaterial(materialID) {
  const c = state.selectedCase;
  if (!c || !materialID) return;
  const material = state.materials.find((m) => m.id === materialID);
  if (!material) return;
  const qtyInput = $(`[data-qty-for="${materialID}"]`);
  const quantity = Math.max(1, Number(qtyInput?.value || 1));
  const unassigned = unassignedStock(material);
  if (quantity <= unassigned) {
    await postCaseMaterial(c.id, { material_id: materialID, quantity, transfers: [] }, "Material added to case");
    return;
  }
  const needed = quantity - unassigned;
  const otherCases = (material.cases || []).filter((existing) => existing.id !== c.id && existing.quantity > 0);
  const maxTransferable = otherCases.reduce((sum, existing) => sum + existing.quantity, 0);
  if (needed > maxTransferable) {
    toast(`Only ${unassigned + maxTransferable} units available to add or transfer.`, true);
    return;
  }
  openTransferCaseMaterialModal(material, quantity, unassigned, needed, otherCases);
}

function openTransferCaseMaterialModal(material, totalQuantity, unassigned, needed, otherCases) {
  const target = state.selectedCase;
  const rows = otherCases.map((src) => `
    <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;padding:8px 0;border-bottom:1px solid var(--border)">
      <div>
        <strong>Case #${escapeHTML(src.number)}</strong>${src.name ? ` · ${escapeHTML(src.name)}` : ""}
        <div class="muted" style="font-size:12px">${src.quantity} available in this case</div>
      </div>
      <input type="number" min="0" max="${Math.min(src.quantity, needed)}" value="0" data-transfer-case="${escapeHTML(src.id)}" data-case-avail="${src.quantity}" style="width:76px;padding:4px 6px">
    </div>
  `).join("");
  openModal(
    `Transfer ${material.name}`,
    `Not enough in single storage (${unassigned} available, ${totalQuantity} requested).`,
    `<div>
      <p style="margin-top:0"><strong>${unassigned}</strong> will be taken from single storage. Select <strong>${needed}</strong> more from other case(s) to transfer to Case #${escapeHTML(target.number)}:</p>
      ${rows}
      <div id="transfer-remaining" class="muted" style="margin-top:10px;font-size:13px">Remaining to select: ${needed}</div>
    </div>`,
    "Transfer & add",
    async (event) => {
      event.preventDefault();
      const transfers = [];
      let sum = 0;
      event.currentTarget.querySelectorAll("[data-transfer-case]").forEach((input) => {
        const qty = Number(input.value || 0);
        if (qty > 0) {
          transfers.push({ case_id: input.dataset.transferCase, quantity: qty });
          sum += qty;
        }
      });
      if (sum !== needed) {
        toast(`Please select exactly ${needed} unit(s) to transfer (currently ${sum}).`, true);
        return;
      }
      await postCaseMaterial(target.id, { material_id: material.id, quantity: totalQuantity, transfers }, `Added ${totalQuantity} × ${material.name} to Case #${target.number}`);
    }
  );
  const transferInputs = [...document.querySelectorAll("#modal-form [data-transfer-case]")];
  const syncTransferLimits = (changed) => {
    const othersSum = transferInputs.reduce((acc, el) => el === changed ? acc : acc + Math.max(0, Number(el.value || 0)), 0);
    if (changed) {
      const avail = Number(changed.dataset.caseAvail || 0);
      const cap = Math.max(0, Math.min(avail, needed - othersSum));
      if (Number(changed.value || 0) > cap) changed.value = cap;
      if (Number(changed.value || 0) < 0) changed.value = 0;
    }
    const totalSelected = transferInputs.reduce((acc, el) => acc + Math.max(0, Number(el.value || 0)), 0);
    transferInputs.forEach((el) => {
      const avail = Number(el.dataset.caseAvail || 0);
      const selfVal = Math.max(0, Number(el.value || 0));
      el.max = Math.max(0, Math.min(avail, needed - (totalSelected - selfVal)));
    });
    const rem = $("#transfer-remaining");
    if (rem) rem.textContent = `Remaining to select: ${Math.max(0, needed - totalSelected)}`;
  };
  transferInputs.forEach((el) => el.addEventListener("input", () => syncTransferLimits(el)));
}

async function postCaseMaterial(caseID, body, successMessage) {
  const url = `/api/cases/${caseID}/materials`;
  try {
    await api(url, { method: "POST", body: JSON.stringify(body) });
    toast(successMessage);
    closeModal();
    await loadCommon();
    await renderPage();
  } catch (error) {
    handleStockMutationError(error, "Move to Case", async (resolution) => {
      await api(url, { method: "POST", body: JSON.stringify({ ...body, ...resolution }) });
    }, successMessage);
  }
}