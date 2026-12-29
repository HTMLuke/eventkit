const casePreviewCache = new Map();
const setPreviewCache = new Map();
let activePreviewEl = null;
let previewTimer = null;

function removeCasePreview() {
  clearTimeout(previewTimer);
  previewTimer = null;
  if (activePreviewEl) {
    activePreviewEl.remove();
    activePreviewEl = null;
  }
}

function showPreviewTooltip(trigger, loadItems, emptyText, formatItem) {
  removeCasePreview();
  previewTimer = setTimeout(async () => {
    const rect = trigger.getBoundingClientRect();
    const tip = document.createElement("div");
    tip.className = "case-preview-tooltip";
    tip.style.left = `${Math.min(rect.left, window.innerWidth - 260)}px`;
    tip.style.top = `${rect.bottom + 6}px`;
    tip.textContent = "Loading…";
    document.body.appendChild(tip);
    activePreviewEl = tip;

    try {
      const items = await loadItems();
      if (activePreviewEl !== tip) return;

      if (!items.length) {
        tip.innerHTML = `<span class="muted">${emptyText}</span>`;
        return;
      }
      const visible = items.slice(0, 5);
      const rest = items.length - visible.length;
      tip.innerHTML =
        visible.map(formatItem).join("") +
        (rest > 0 ? `<div class="muted">+ ${rest} more…</div>` : "");
    } catch {
      if (activePreviewEl === tip) tip.textContent = "Couldn’t load preview";
    }
  }, 400);
}

document.addEventListener("pointerenter", (event) => {
  const caseTrigger = event.target.closest?.("[data-case-preview]");
  if (caseTrigger) {
    const caseId = caseTrigger.dataset.casePreview;
    if (!caseId) return;
    showPreviewTooltip(
      caseTrigger,
      async () => {
        let items = casePreviewCache.get(caseId);
        if (!items) {
          items = await api(`/api/cases/${caseId}/materials`);
          casePreviewCache.set(caseId, items);
        }
        return items || [];
      },
      "Empty case",
      (m) => `<div><strong>${m.quantity}×</strong> ${escapeHTML(m.material_name)}</div>`
    );
    return;
  }

  const setTrigger = event.target.closest?.("[data-set-preview]");
  if (!setTrigger) return;
  const setId = setTrigger.dataset.setPreview;
  if (!setId) return;

  showPreviewTooltip(
    setTrigger,
    async () => {
      let items = setPreviewCache.get(setId);
      if (!items) {
        items = await api(`/api/sets/${setId}/items`);
        setPreviewCache.set(setId, items);
      }
      return items || [];
    },
    "Empty set",
    (item) => {
      const label = item.type === "case"
        ? `Case #${item.case_number}${item.case_name ? ` · ${item.case_name}` : ""}`
        : item.material_name;
      return `<div><strong>${item.quantity}×</strong> ${escapeHTML(label)}</div>`;
    }
  );
}, true);

document.addEventListener("pointerleave", (event) => {
  if (event.target.closest?.("[data-case-preview], [data-set-preview]")) {
    removeCasePreview();
  }
}, true);

document.addEventListener("click", (event) => {
  if (event.target.closest?.('[data-action="goto-case"], [data-action="open-set"], [data-action="quick-add-set-case"], [data-action="remove-set-item"]')) {
    removeCasePreview();
  }
}, true);

function renderSets() {
  const query = (state.filter || "").trim().toLowerCase();
  const rows = state.sets.filter((s) => !query || `${s.name || ""}`.toLowerCase().includes(query));

  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">Sets <span class="nav-count">(${state.sets.length})</span></div>
        <div class="panel-subtitle">${state.sets.length} set${state.sets.length === 1 ? "" : "s"} · click a set to manage its cases &amp; materials</div>
      </div>
      <div class="section-tools">
        <input class="search-box" placeholder="⌕  Search sets..." value="${escapeHTML(state.filter || "")}" data-action="set-filter">
      </div>
    </div>
    ${rows.length
      ? `<div class="table-wrap"><table><thead><tr><th>Name</th><th>Contents</th><th></th></tr></thead><tbody>${rows.map((s) => `<tr style="cursor:pointer" data-action="open-set" data-id="${escapeHTML(s.id)}"><td><strong>${escapeHTML(s.name)}</strong></td><td><span class="muted">${s.item_count != null ? `${s.item_count} item${s.item_count === 1 ? "" : "s"}` : "—"}</span></td><td><div class="table-actions"><button type="button" class="button button-secondary button-small" data-action="edit-set" data-id="${escapeHTML(s.id)}">Rename</button><button type="button" class="delete-button" aria-label="Remove set ${escapeHTML(s.name)}" data-action="delete-set" data-id="${escapeHTML(s.id)}">Remove</button></div></td></tr>`).join("")}</tbody></table></div>`
      : emptyState(
          query ? "No matching sets" : "No sets yet",
          query ? "Try another search or create a set." : "Create a set to bundle cases and individual materials under one name.",
          "New set",
          "add-set"
        )}
  </section>`;
}

async function renderSetDetail() {
  const s = state.selectedSet;
  const items = await api(`/api/sets/${s.id}/items`);
  $("#page-heading").textContent = "";
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">${escapeHTML(s.name)}</div>
        <div class="panel-subtitle">${items.length} entr${items.length === 1 ? "y" : "ies"} in this set</div>
      </div>
      <div class="section-tools">
        <button type="button" class="button button-secondary" data-action="close-set">← Back to sets</button>
      </div>
    </div>
    <div class="case-detail-grid">
      <div class="case-panel-box">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px;gap:8px">
          <strong>Add cases or materials</strong>
          <select id="set-filter-type" class="search-box" style="padding:4px 6px;font-size:12px">
            <option value="all"${state.setFilterType === "all" || !state.setFilterType ? " selected" : ""}>All</option>
            <option value="case"${state.setFilterType === "case" ? " selected" : ""}>Cases only</option>
            <option value="material"${state.setFilterType === "material" ? " selected" : ""}>Materials only</option>
          </select>
        </div>
        <input id="set-item-search" class="search-box" style="width:100%;margin-bottom:10px" placeholder="⌕  Search cases or materials..." value="${escapeHTML(state.setItemSearch || "")}">
        <div id="set-item-picker" style="max-height:360px;overflow-y:auto;display:flex;flex-direction:column;gap:8px"></div>
      </div>
      <div style="border:1px solid var(--border);border-radius:10px;padding:14px">
        <strong style="display:block;margin-bottom:10px">In this set (${items.length})</strong>
        ${items.length ? `<div class="table-wrap"><table><thead><tr><th>Item</th><th>Type</th><th>Qty</th><th></th></tr></thead><tbody>${items.map((item) => {
          const isCase = item.type === "case";
          const label = isCase
            ? `Case #${escapeHTML(item.case_number)}${item.case_name ? ` · ${escapeHTML(item.case_name)}` : ""}`
            : escapeHTML(item.material_name);
          const rowAttrs = isCase
            ? `style="cursor:pointer" data-action="goto-case" data-case-id="${escapeHTML(item.case_id)}" data-case-preview="${escapeHTML(item.case_id)}"`
            : "";
          return `<tr ${rowAttrs}>
            <td><strong>${label}</strong></td>
            <td><span class="badge">${isCase ? "Case" : "Material"}</span></td>
            <td>${item.quantity}</td>
            <td><div class="table-actions"><button type="button" class="delete-button" data-action="remove-set-item" data-line-id="${escapeHTML(item.id)}">Remove</button></div></td>
          </tr>`;
        }).join("")}</tbody></table></div>` : `<div style="padding:24px;text-align:center" class="muted">No cases or materials in this set yet.</div>`}
      </div>
    </div>
  </section>`;

  const addedCaseIDs = new Set(
    (items || []).filter((i) => i.type === "case" && i.case_id).map((i) => String(i.case_id))
  );

  const directMaterialQtyByID = new Map();
  for (const i of items || []) {
    if (i.type === "material" && i.material_id) {
      const key = String(i.material_id);
      directMaterialQtyByID.set(key, (directMaterialQtyByID.get(key) || 0) + Number(i.quantity || 0));
    }
  }

  // Materials already covered by cases assigned to this set
  const caseMaterialQtyByID = new Map();
  for (const ci of (items || []).filter((i) => i.type === "case" && i.case_id)) {
    const caseQty = Number(ci.quantity || 1);
    const caseID = String(ci.case_id);
    for (const m of state.materials || []) {
      const inCase = (m.cases || []).find((c) => String(c.id) === caseID);
      if (inCase) {
        const key = String(m.id);
        caseMaterialQtyByID.set(key, (caseMaterialQtyByID.get(key) || 0) + caseQty * Number(inCase.quantity || 0));
      }
    }
  }

  const renderPicker = () => {
    const query = (state.setItemSearch || "").trim().toLowerCase();
    const hasQuery = query.length > 0;
    const filter = state.setFilterType || "all";

    const matchingCases = (filter === "all" || filter === "case")
      ? state.cases.filter((c) => {
          const isAdded = addedCaseIDs.has(String(c.id));
          if (isAdded && !hasQuery) return false;
          return !hasQuery || `#${c.number} ${c.name || ""}`.toLowerCase().includes(query);
        })
      : [];

    const matchingMaterials = (filter === "all" || filter === "material")
      ? state.materials.filter((m) => {
          const key = String(m.id);
          const remainingStock = Math.max(
            0,
            Number(m.total_quantity || 0) - (directMaterialQtyByID.get(key) || 0) - (caseMaterialQtyByID.get(key) || 0)
          );
          if (remainingStock <= 0 && !hasQuery) return false;
          return !hasQuery || `${m.name} ${m.sku} ${m.tag || ""}`.toLowerCase().includes(query);
        })
      : [];

    const picker = $("#set-item-picker");
    if (!matchingCases.length && !matchingMaterials.length) {
      picker.innerHTML = `<div class="muted" style="padding:16px;text-align:center">No matching cases or materials.</div>`;
      return;
    }

    const caseRows = matchingCases.map((c) => {
      const isAdded = addedCaseIDs.has(String(c.id));
      const existing = isAdded ? items.find((i) => i.type === "case" && String(i.case_id) === String(c.id)) : null;
      return `<div class="case-picker-row"${isAdded ? ` style="opacity:0.65"` : ""}>
        <div style="min-width:0;flex:1">
          <button type="button" class="case-picker-case-link" data-action="goto-case" data-case-id="${escapeHTML(c.id)}" data-case-preview="${escapeHTML(c.id)}">Case #${escapeHTML(c.number)}${c.name ? ` · ${escapeHTML(c.name)}` : ""}</button>
          <div style="font-size:12px;display:flex;gap:6px;align-items:center"><span class="badge">Case</span>${isAdded ? `<span class="badge">Unavailable</span><span class="muted">${existing?.quantity || 1} in set</span>` : ""}</div>
        </div>
        <div class="case-picker-controls">
          ${isAdded
            ? `<button type="button" class="button button-secondary button-small" disabled aria-disabled="true">Unavailable</button>`
            : `<input type="number" min="1" value="1" aria-label="Case quantity to add" data-set-case-qty-for="${escapeHTML(c.id)}" style="width:64px;padding:4px 6px">
               <button type="button" class="button button-primary button-small" data-action="quick-add-set-case" data-id="${escapeHTML(c.id)}">Add</button>`
          }
        </div>
      </div>`;
    }).join("");

    const materialRows = matchingMaterials.map((m) => {
      const key = String(m.id);
      const directQty = directMaterialQtyByID.get(key) || 0;
      const inCasesQty = caseMaterialQtyByID.get(key) || 0;
      const totalQty = Number(m.total_quantity || 0);
      const remainingStock = Math.max(0, totalQty - directQty - inCasesQty);
      const isExhausted = remainingStock <= 0;
      const coveredParts = [];
      if (inCasesQty > 0) coveredParts.push(`${inCasesQty} in case(s)`);
      if (directQty > 0) coveredParts.push(`${directQty} direct`);
      const coveredText = coveredParts.length ? ` · ${coveredParts.join(" + ")} in set` : "";

      return `<div class="case-picker-row"${isExhausted ? ` style="opacity:0.65"` : ""}>
        <div style="min-width:0;flex:1">
          <div style="font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${escapeHTML(m.name)}</div>
          <div style="font-size:12px;display:flex;gap:6px;align-items:center;flex-wrap:wrap"><span class="badge">Material</span><span class="muted">${escapeHTML(m.sku)} · ${remainingStock} free / ${totalQty} total${escapeHTML(coveredText)}</span>${isExhausted ? `<span class="badge">Unavailable</span>` : ""}</div>
        </div>
        <div class="case-picker-controls">
          ${isExhausted
            ? `<button type="button" class="button button-secondary button-small" disabled aria-disabled="true">Unavailable</button>`
            : `<input type="number" min="1" max="${remainingStock}" value="1" data-set-qty-for="${escapeHTML(m.id)}" style="width:64px;padding:4px 6px">
               <button type="button" class="button button-primary button-small" data-action="quick-add-set-material" data-id="${escapeHTML(m.id)}">Add</button>`
          }
        </div>
      </div>`;
    }).join("");

    picker.innerHTML = caseRows + materialRows;

    picker.querySelectorAll("[data-set-qty-for]").forEach((input) => {
      input.addEventListener("input", () => {
        const max = Number(input.max || 0);
        if (Number(input.value) > max) input.value = max;
        if (Number(input.value) < 1 && max >= 1) input.value = 1;
      });
    });
  };

  renderPicker();

  $("#set-item-search").addEventListener("input", (event) => {
    state.setItemSearch = event.target.value;
    renderPicker();
  });

  $("#set-filter-type").addEventListener("change", (event) => {
    state.setFilterType = event.target.value;
    renderPicker();
  });
}

function openSetModal(existing) {
  openModal(
    existing ? `Rename set` : "New set",
    existing ? "Update the name for this set." : "Give your set a descriptive name (e.g. Small PA Setup, DJ Bundle).",
    `<div class="form-grid">${field("Name", "name", "text", true, "e.g. FOH Audio Set, Lighting Kit A", true, existing ? existing.name : "")}</div>`,
    existing ? "Save" : "Create set",
    async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(event.currentTarget));
      try {
        if (existing) {
          await api(`/api/sets/${existing.id}`, { method: "PUT", body: JSON.stringify({ name: data.name }) });
          toast("Set updated");
        } else {
          await api("/api/sets", { method: "POST", body: JSON.stringify({ name: data.name }) });
          toast("Set created");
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

async function deleteSet(id) {
  await api(`/api/sets/${id}`, { method: "DELETE" });
  await loadCommon();
  await renderPage();
}

async function removeSetItem(lineID) {
  if (!state.selectedSet || !lineID) return;
  try {
    await api(`/api/sets/${state.selectedSet.id}/items/${lineID}`, { method: "DELETE" });
    toast("Item removed from set");
    await loadCommon();
    await renderPage();
  } catch (error) {
    toast(error.message, true);
  }
}

async function quickAddSetCase(caseID) {
  const s = state.selectedSet;
  if (!s || !caseID) return;
  const quantity = Math.max(1, Number($(`[data-set-case-qty-for="${caseID}"]`)?.value || 1));

  let setItems = [];
  try {
    setItems = await api(`/api/sets/${s.id}/items`);
  } catch (error) {
    toast(error.message, true);
    return;
  }

  const conflicts = [];
  for (const m of state.materials || []) {
    const inTargetCase = (m.cases || []).find((c) => String(c.id) === String(caseID));
    if (!inTargetCase) continue;

    const neededForCase = quantity * Number(inTargetCase.quantity || 0);
    if (neededForCase <= 0) continue;

    const total = Number(m.total_quantity || 0);
    const directLines = (setItems || []).filter(
      (i) => i.type === "material" && String(i.material_id) === String(m.id)
    );
    const directQty = directLines.reduce((sum, i) => sum + Number(i.quantity || 0), 0);

    let inOtherCasesQty = 0;
    for (const ci of (setItems || []).filter((i) => i.type === "case" && i.case_id && String(i.case_id) !== String(caseID))) {
      const otherCaseEntry = (m.cases || []).find((c) => String(c.id) === String(ci.case_id));
      if (otherCaseEntry) {
        inOtherCasesQty += Number(ci.quantity || 1) * Number(otherCaseEntry.quantity || 0);
      }
    }

    const overflow = inOtherCasesQty + directQty + neededForCase - total;
    if (overflow > 0) {
      conflicts.push({
        material: m,
        total,
        neededForCase,
        directQty,
        directLines,
        inOtherCasesQty,
        overflow,
        reduceBy: Math.min(directQty, overflow),
        unresolvable: overflow > directQty
      });
    }
  }

  if (!conflicts.length) {
    await executeAddSetCase(s.id, caseID, quantity);
    return;
  }

  const targetCase = state.cases.find((c) => String(c.id) === String(caseID));
  const caseLabel = targetCase
    ? `Case #${targetCase.number}${targetCase.name ? ` · ${targetCase.name}` : ""}`
    : "this case";
  const hasUnresolvable = conflicts.some((c) => c.unresolvable);

  const rowsHTML = conflicts.map((c) => {
    const newDirect = Math.max(0, c.directQty - c.reduceBy);
    return `<div style="padding:10px 0;border-bottom:1px solid var(--border)">
      <div><strong>${escapeHTML(c.material.name)}</strong> <span class="muted">(${escapeHTML(c.material.sku)})</span></div>
      <div style="font-size:13px;margin-top:4px">
        In case: <strong>${c.neededForCase}</strong> · Direct in set: <strong>${c.directQty}</strong>${c.inOtherCasesQty > 0 ? ` · In other cases in set: <strong>${c.inOtherCasesQty}</strong>` : ""} · Total stock: <strong>${c.total}</strong>
      </div>
      <div style="font-size:13px;margin-top:2px" class="muted">
        ${c.unresolvable
          ? `Not enough direct stock in this set to free up the missing ${c.overflow} automatically.`
          : newDirect === 0
            ? `→ Removes the ${c.reduceBy} individual unit(s) from this set.`
            : `→ Reduces individual booking in this set from ${c.directQty} to ${newDirect} (−${c.reduceBy}).`
        }
      </div>
    </div>`;
  }).join("");

  openModal(
    "Conflict adding case",
    `${caseLabel} exceeds total stock together with individual materials in this set.`,
    `<div>
      <p style="margin-top:0">To add <strong>${escapeHTML(caseLabel)}</strong> completely, the following individual items in this set need to be adjusted:</p>
      ${rowsHTML}
    </div>`,
    hasUnresolvable ? null : "Reduce individual & add case",
    hasUnresolvable
      ? null
      : async (event) => {
          event.preventDefault();
          try {
            for (const c of conflicts) {
              let toRemove = c.reduceBy;
              for (const line of c.directLines) {
                if (toRemove <= 0) break;
                const lineQty = Number(line.quantity || 0);
                const keepQty = lineQty > toRemove ? lineQty - toRemove : 0;
                await api(`/api/sets/${s.id}/items/${line.id}`, { method: "DELETE" });
                if (keepQty > 0) {
                  await api(`/api/sets/${s.id}/items`, {
                    method: "POST",
                    body: JSON.stringify({
                      type: "material",
                      material_id: c.material.id,
                      quantity: keepQty
                    })
                  });
                }
                toRemove -= Math.min(lineQty, toRemove);
              }
            }
            closeModal();
            await executeAddSetCase(s.id, caseID, quantity);
          } catch (error) {
            toast(error.message, true);
          }
        }
  );
}

async function executeAddSetCase(setID, caseID, quantity) {
  try {
    await api(`/api/sets/${setID}/items`, {
      method: "POST",
      body: JSON.stringify({ type: "case", case_id: caseID, quantity })
    });
    toast("Case added to set");
    await loadCommon();
    await renderPage();
  } catch (error) {
    handleStockMutationError(error, "Move to Set", async (resolution) => {
      await api(`/api/sets/${setID}/items`, {
        method: "POST",
        body: JSON.stringify({ type: "case", case_id: caseID, quantity, ...resolution })
      });
    }, "Case added to set");
  }
}

async function quickAddSetMaterial(materialID) {
  const s = state.selectedSet;
  if (!s || !materialID) return;
  const qtyInput = $(`[data-set-qty-for="${materialID}"]`);
  const quantity = Math.max(1, Number(qtyInput?.value || 1));
  try {
    await api(`/api/sets/${s.id}/items`, {
      method: "POST",
      body: JSON.stringify({ type: "material", material_id: materialID, quantity })
    });
    toast("Material added to set");
    await loadCommon();
    await renderPage();
  } catch (error) {
    handleStockMutationError(error, "Move to Set", async (resolution) => {
      await api(`/api/sets/${s.id}/items`, {
        method: "POST",
        body: JSON.stringify({ type: "material", material_id: materialID, quantity, ...resolution })
      });
    }, "Material added to set");
  }
}