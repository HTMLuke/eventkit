
const importState = {
  workbook: null,
  sheetNames: [],
  activeSheet: "",
  headers: [],
  rows: [],
  fileName: "",
  mapping: {
    name: "",
    sku: "",
    tag: "",
    total_quantity: "",
    daily_rate: "",
    weight_kg: ""
  },
  weightUnit: "kg", // "kg" | "g"
  skipDuplicatesBySku: false,
  createMissingTags: true,
  mergeDuplicates: null, // null = ask on import, true = merge same material name & sum qty, false = keep separate
  importing: false,
  progress: { done: 0, total: 0, errors: [] }
};

function ensureSheetJS() {
  if (window.XLSX) return Promise.resolve(window.XLSX);
  return Promise.reject(
    new Error("XLSX is not loaded. Please provide /js/vendor/xlsx.full.min.js locally.")
  );
}

function resetImportState() {
  importState.workbook = null;
  importState.sheetNames = [];
  importState.activeSheet = "";
  importState.headers = [];
  importState.rows = [];
  importState.fileName = "";
  importState.mapping = {
    name: "",
    sku: "",
    tag: "",
    total_quantity: "",
    daily_rate: "",
    weight_kg: ""
  };
  importState.weightUnit = "kg";
  importState.skipDuplicatesBySku = false;
  importState.createMissingTags = true;
  importState.mergeDuplicates = null;
  importState.importing = false;
  importState.progress = { done: 0, total: 0, errors: [] };
}

function repairMojibake(text) {
  const str = String(text ?? "");
  if (!/[ÃÂ][^\s]|\uFFFD/.test(str)) return str;
  try {
    const bytes = new Uint8Array(str.length);
    for (let i = 0; i < str.length; i++) {
      const code = str.charCodeAt(i);
      if (code > 0xff) return str;
      bytes[i] = code;
    }
    const decoded = new TextDecoder("utf-8", { fatal: false }).decode(bytes);
    if (!decoded.includes("\uFFFD")) return decoded;
  } catch (_) {
    // ignore
  }
  return str;
}

function cleanText(value) {
  return repairMojibake(String(value ?? "")).normalize("NFC").trim();
}

function normalizeKey(value) {
  return cleanText(value).toLowerCase().replace(/\s+/g, " ");
}

function autoDetectMapping(headers) {
  const matchers = {
    name: /^(name|material|item|title|product|artikel|bezeichnung|gerät|geraet)$/i,
    sku: /^(sku|code|art\.?-?nr|artikelnummer|seriennummer|serial|number|nr|id)$/i,
    tag: /^(tag|tags|category|group|kategorie|gruppe|bereich|bühne|buehne)$/i,
    total_quantity: /^(qty|quantity|total_quantity|stock|count|menge|bestand|anzahl|stück|stueck|stückzahl|stueckzahl)$/i,
    daily_rate: /^(daily_rate|rate|price|day_rate|tagespreis|preis|eur|€)$/i,
    weight_kg: /^(weight|weight_kg|kg|g|grams|gramm|gewicht)$/i
  };

  const next = {
    name: "",
    sku: "",
    tag: "",
    total_quantity: "",
    daily_rate: "",
    weight_kg: ""
  };

  headers.forEach((header) => {
    const clean = cleanText(header);
    if (!clean) return;
    for (const [fieldKey, regex] of Object.entries(matchers)) {
      if (!next[fieldKey] && regex.test(clean)) {
        next[fieldKey] = header;
      }
    }
  });

  return next;
}

function parseNumber(value, fallback = 0) {
  if (value === null || value === undefined || value === "") return fallback;
  if (typeof value === "number") return Number.isFinite(value) ? value : fallback;
  const cleaned = cleanText(value)
    .replace(/\s+/g, "")
    .replace(/€/g, "")
    .replace(/\.(?=\d{3}(?:,|$))/g, "")
    .replace(",", ".");
  const parsed = Number(cleaned);
  return Number.isFinite(parsed) ? parsed : fallback;
}

// Name-only duplicate scan: SKU is NOT used for merging/grouping here.
function scanRowsForDuplicates(rows, mapping) {
  if (!rows.length || !mapping.name) {
    return { mode: "name", groups: [], totalDuplicateRows: 0 };
  }

  const buckets = new Map();

  rows.forEach((row, idx) => {
    const rawName = cleanText(row[mapping.name]);
    const key = normalizeKey(rawName);
    if (!key) return;

    if (!buckets.has(key)) {
      buckets.set(key, { key, label: rawName, count: 0, rowIndices: [] });
    }
    const bucket = buckets.get(key);
    bucket.count += 1;
    bucket.rowIndices.push(idx);
  });

  const groups = Array.from(buckets.values()).filter((g) => g.count > 1);
  const totalDuplicateRows = groups.reduce((sum, g) => sum + (g.count - 1), 0);
  return { mode: "name", groups, totalDuplicateRows };
}

function buildEffectiveRows() {
  const { rows, mapping, mergeDuplicates } = importState;
  if (!mergeDuplicates || !mapping.name) {
    return rows.map((row) => ({ row, quantityOverride: null }));
  }

  const scan = scanRowsForDuplicates(rows, mapping);
  if (!scan.groups.length) {
    return rows.map((row) => ({ row, quantityOverride: null }));
  }

  const hasQtyCol = Boolean(mapping.total_quantity);
  const mergedMap = new Map();
  const order = [];

  rows.forEach((row) => {
    const key = normalizeKey(row[mapping.name]);
    const rowQty = hasQtyCol ? Math.max(0, Math.round(parseNumber(row[mapping.total_quantity], 1))) : 1;

    if (!key) {
      order.push({ row, quantityOverride: hasQtyCol ? rowQty : 1 });
      return;
    }

    if (!mergedMap.has(key)) {
      const entry = {
        row: { ...row },
        quantityOverride: hasQtyCol ? rowQty : 1
      };
      mergedMap.set(key, entry);
      order.push(entry);
    } else {
      const entry = mergedMap.get(key);
      entry.quantityOverride += hasQtyCol ? rowQty : 1;
      if (mapping.sku && !cleanText(entry.row[mapping.sku]) && cleanText(row[mapping.sku])) {
        entry.row[mapping.sku] = row[mapping.sku];
      }
      if (mapping.tag && !cleanText(entry.row[mapping.tag]) && cleanText(row[mapping.tag])) {
        entry.row[mapping.tag] = row[mapping.tag];
      }
    }
  });

  return order;
}

function parseSheetRows(sheetName) {
  const XLSX = window.XLSX;
  const sheet = importState.workbook.Sheets[sheetName];
  if (!sheet) return;

  const matrix = XLSX.utils.sheet_to_json(sheet, { header: 1, defval: "", raw: false });
  if (!matrix.length) {
    importState.headers = [];
    importState.rows = [];
    return;
  }

  const rawHeaders = matrix[0].map((cell, idx) => {
    const label = cleanText(cell);
    return label || `Column ${idx + 1}`;
  });

  const dataRows = matrix
    .slice(1)
    .filter((row) => row.some((cell) => cleanText(cell) !== ""))
    .map((row) => {
      const obj = {};
      rawHeaders.forEach((header, idx) => {
        const val = row[idx] ?? "";
        obj[header] = typeof val === "string" ? cleanText(val) : val;
      });
      return obj;
    });

  importState.activeSheet = sheetName;
  importState.headers = rawHeaders;
  importState.rows = dataRows;
  importState.mapping = autoDetectMapping(rawHeaders);
  importState.mergeDuplicates = null;

  console.log("[import] headers:", rawHeaders);
  console.log("[import] auto mapping:", importState.mapping);
  console.log("[import] duplicate scan:", scanRowsForDuplicates(dataRows, importState.mapping));
}

function decodeCsvBuffer(buffer) {
  const utf8 = new TextDecoder("utf-8", { fatal: false }).decode(buffer);
  if (!utf8.includes("\uFFFD") && !/[ÃÂ][^\s]/.test(utf8)) {
    return utf8;
  }
  try {
    return new TextDecoder("windows-1252").decode(buffer);
  } catch (_) {
    return utf8;
  }
}

async function handleImportFile(file) {
  if (!file) return;
  try {
    await ensureSheetJS();
    const buffer = await file.arrayBuffer();
    const isCsv = /\.csv$/i.test(file.name) || file.type === "text/csv";
    const workbook = isCsv
      ? window.XLSX.read(decodeCsvBuffer(buffer), { type: "string" })
      : window.XLSX.read(buffer, { type: "array", codepage: 65001 });

    if (!workbook.SheetNames.length) {
      toast("The file contains no sheets.", true);
      return;
    }
    importState.workbook = workbook;
    importState.sheetNames = workbook.SheetNames;
    importState.fileName = cleanText(file.name);
    importState.progress = { done: 0, total: 0, errors: [] };
    parseSheetRows(workbook.SheetNames[0]);
    renderImportModalContent();
  } catch (err) {
    toast(err.message || "Could not read XLS file.", true);
  }
}

function openDuplicateMergeModal(scan, onDone) {
  const topGroups = scan.groups.slice(0, 8);
  const moreCount = Math.max(0, scan.groups.length - topGroups.length);
  const hasQtyCol = Boolean(importState.mapping.total_quantity);

  const bodyHtml = `
    <p style="margin:0 0 10px">
      Found <strong>${scan.groups.length}</strong> repeated <strong>material name</strong> group(s)
      (<strong>${scan.totalDuplicateRows}</strong> extra row(s)).
      SKU is ignored for grouping.
    </p>
    <p class="muted" style="margin:0 0 12px;font-size:12px">
      ${
        hasQtyCol
          ? "Merging combines matching material names and sums their quantities."
          : "Merging combines matching material names and uses the row count as <strong>total_quantity</strong>."
      }
    </p>
    <div style="max-height:190px;overflow:auto;border:1px solid var(--border);border-radius:8px;padding:8px 12px;font-size:12px">
      <ul style="margin:0;padding-left:18px">
        ${topGroups.map((g) => `<li><strong>${escapeHTML(g.label)}</strong> — ${g.count} rows → qty ${g.count}</li>`).join("")}
        ${moreCount ? `<li class="muted">+ ${moreCount} more group(s)</li>` : ""}
      </ul>
    </div>
    <div style="display:flex;gap:8px;justify-content:flex-end;margin-top:16px">
      <button type="button" class="button button-secondary" id="dup-choice-separate">Keep separate</button>
      <button type="button" class="button button-primary" id="dup-choice-merge">Merge same name &amp; count</button>
    </div>
  `;

  openModal("Repeated material names detected", "Merge identical names into quantity?", bodyHtml, null, null);

  const sepBtn = document.getElementById("dup-choice-separate");
  const mergeBtn = document.getElementById("dup-choice-merge");
  const finish = (shouldMerge) => {
    importState.mergeDuplicates = shouldMerge;
    closeModal();
    toast(shouldMerge
      ? "Duplicate material names will be merged and counted"
      : "Duplicate material names will be kept separate"
    );
    if (typeof onDone === "function") onDone(shouldMerge);
  };
  if (sepBtn) sepBtn.addEventListener("click", () => finish(false), { once: true });
  if (mergeBtn) mergeBtn.addEventListener("click", () => finish(true), { once: true });
}

function mappingSelect(fieldKey, label, required = false) {
  const selected = importState.mapping[fieldKey] || "";
  const options = [
    `<option value="">${required ? "Select column" : "Do not map"}</option>`,
    ...importState.headers.map(
      (h) => `<option value="${escapeHTML(h)}"${selected === h ? " selected" : ""}>${escapeHTML(h)}</option>`
    )
  ].join("");

  return `
    <div class="field">
      <label for="map-${fieldKey}">${escapeHTML(label)}${required ? " *" : ""}</label>
      <select id="map-${fieldKey}" data-import-map="${fieldKey}" class="form-control">${options}</select>
    </div>
  `;
}

function renderImportModalContent() {
  const container = document.getElementById("import-modal-body");
  if (!container) return;

  const hasLoadedFile = Boolean(importState.fileName && importState.rows.length);

  const fileField = hasLoadedFile
    ? `
      <div class="field">
        <label>Selected file</label>
        <div class="event-assignment-row" style="height:46px;padding:0 12px">
          <span><strong>${escapeHTML(importState.fileName)}</strong></span>
          <button type="button" class="button button-secondary button-small" data-import-change-file>Change file</button>
        </div>
      </div>
    `
    : `
      <div class="field ${importState.sheetNames.length ? "" : "field-full"}">
        <label for="import-xls-file">XLS / XLSX / CSV file</label>
        <label for="import-xls-file" class="file-dropzone" id="import-dropzone" style="padding:14px">
          <input id="import-xls-file" type="file" accept=".xls,.xlsx,.csv" class="file-dropzone-input">
          <span class="file-dropzone-title">Click to upload or drag &amp; drop</span>
          <span class="file-dropzone-hint">Supports .xls, .xlsx, and .csv</span>
        </label>
      </div>
    `;

  const sheetSelect = importState.sheetNames.length
    ? `
      <div class="field">
        <label for="import-sheet">Sheet</label>
        <select id="import-sheet" data-import-sheet class="form-control">
          ${importState.sheetNames
            .map((s) => `<option value="${escapeHTML(s)}"${s === importState.activeSheet ? " selected" : ""}>${escapeHTML(s)}</option>`)
            .join("")}
        </select>
      </div>
    `
    : "";

  const scan = scanRowsForDuplicates(importState.rows, importState.mapping);

  const statusText =
    importState.mergeDuplicates === true
      ? "<strong>Will merge same material names &amp; sum quantity.</strong>"
      : importState.mergeDuplicates === false
        ? "<strong>Will keep rows separate.</strong>"
        : "You’ll be asked before importing.";

  const duplicateBanner = scan.groups.length
    ? `
      <div style="margin-top:12px;padding:12px 14px;border-radius:10px;border:1.5px solid ${importState.mergeDuplicates ? "#2563eb" : "#d97706"};background:${importState.mergeDuplicates ? "#eff6ff" : "#fffbeb"};display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
        <div style="min-width:0;flex:1">
          <div style="font-size:13px;font-weight:700;color:${importState.mergeDuplicates ? "#1e40af" : "#92400e"};margin-bottom:2px">
            ${importState.mergeDuplicates ? "Merge mode active: same names will be combined" : "Keep separate mode active"}
          </div>
          <div style="font-size:12px;color:#334155">
            ${scan.groups.length} material name group(s) appear multiple times (${scan.totalDuplicateRows} extra row(s)). SKU is not used for grouping.
          </div>
        </div>
        <button type="button" class="button button-secondary button-small" data-open-dup-modal>Change mode</button>
      </div>
    `
    : "";

  const weightUnitField = importState.mapping.weight_kg
    ? `
      <div class="field field-full">
        <label for="import-weight-unit">Weight unit in file</label>
        <select id="import-weight-unit" data-import-weight-unit class="form-control">
          <option value="kg"${importState.weightUnit === "kg" ? " selected" : ""}>Kilograms</option>
          <option value="g"${importState.weightUnit === "g" ? " selected" : ""}>Grams</option>
        </select>
      </div>
    `
    : "";

  const mappingSection = importState.headers.length
    ? `
      <div style="margin-top:16px">
        <div class="panel-title" style="margin-bottom:8px">Column mapping</div>
        <div class="form-grid">
          ${mappingSelect("name", "Material name", true)}
          ${mappingSelect("sku", "SKU", false)}
          ${mappingSelect("tag", "Tag")}
          ${mappingSelect("total_quantity", "Total quantity")}
          ${mappingSelect("daily_rate", "Daily rate (€)")}
          ${mappingSelect("weight_kg", "Weight")}
          ${weightUnitField}
        </div>
        ${duplicateBanner}
        <p class="muted" style="margin:8px 0 0;font-size:12px">${importState.rows.length} rows in file.</p>
      </div>

      <div style="display:flex;flex-wrap:wrap;gap:14px;margin-top:14px">
        <label class="checkbox-inline">
          <input type="checkbox" data-import-opt="createMissingTags"${importState.createMissingTags ? " checked" : ""}>
          Create missing tags automatically
        </label>
        <label class="checkbox-inline">
          <input type="checkbox" data-import-opt="skipDuplicatesBySku"${importState.skipDuplicatesBySku ? " checked" : ""}>
          Skip existing SKUs (already in inventory)
        </label>
      </div>
    `
    : "";

  const errorBox = importState.progress.errors.length
    ? `
      <div class="conflict-warning" style="margin-top:12px">
        <strong>Import warnings (${importState.progress.errors.length}):</strong>
        <ul style="margin:6px 0 0;padding-left:18px">
          ${importState.progress.errors.slice(0, 8).map((e) => `<li>${escapeHTML(e)}</li>`).join("")}
        </ul>
      </div>
    `
    : "";

  container.innerHTML = `
    <div class="form-grid">
      ${fileField}
      ${sheetSelect}
    </div>
    ${mappingSection}
    ${errorBox}
  `;

  const changeFileBtn = container.querySelector("[data-import-change-file]");
  if (changeFileBtn) {
    changeFileBtn.addEventListener("click", () => {
      importState.fileName = "";
      importState.workbook = null;
      importState.sheetNames = [];
      importState.activeSheet = "";
      importState.headers = [];
      importState.rows = [];
      importState.mergeDuplicates = null;
      renderImportModalContent();
      document.getElementById("import-xls-file")?.click();
    });
  }

  const dropzone = document.getElementById("import-dropzone");
  const fileInput = document.getElementById("import-xls-file");
  if (dropzone && fileInput) {
    fileInput.addEventListener("change", () => {
      const file = fileInput.files?.[0];
      if (file) handleImportFile(file);
    });
    ["dragenter", "dragover"].forEach((evt) => {
      dropzone.addEventListener(evt, (e) => {
        e.preventDefault();
        dropzone.classList.add("is-dragover");
      });
    });
    ["dragleave", "drop"].forEach((evt) => {
      dropzone.addEventListener(evt, (e) => {
        e.preventDefault();
        dropzone.classList.remove("is-dragover");
        if (evt === "drop") {
          const file = e.dataTransfer?.files?.[0];
          if (file) handleImportFile(file);
        }
      });
    });
  }

  container.querySelectorAll("[data-import-map]").forEach((sel) => {
    sel.addEventListener("change", () => {
      importState.mapping[sel.dataset.importMap] = sel.value;
      if (sel.dataset.importMap === "name") {
        importState.mergeDuplicates = null;
      }
      renderImportModalContent();
    });
  });

  const weightUnitSel = container.querySelector("[data-import-weight-unit]");
  if (weightUnitSel) {
    weightUnitSel.addEventListener("change", () => {
      importState.weightUnit = weightUnitSel.value === "g" ? "g" : "kg";
    });
  }

  const sheetSel = container.querySelector("[data-import-sheet]");
  if (sheetSel) {
    sheetSel.addEventListener("change", () => {
      parseSheetRows(sheetSel.value);
      renderImportModalContent();
    });
  }

  container.querySelectorAll("[data-import-opt]").forEach((cb) => {
    cb.addEventListener("change", () => {
      importState[cb.dataset.importOpt] = cb.checked;
    });
  });

  const dupBtn = container.querySelector("[data-open-dup-modal]");
  if (dupBtn) {
    dupBtn.addEventListener("click", () => {
      openDuplicateMergeModal(scan, () => {
        openImportModal(true);
      });
    });
  }
}

async function executeImport() {
  const { name: nameCol, sku: skuCol, tag: tagCol, total_quantity: qtyCol, daily_rate: rateCol, weight_kg: weightCol } =
    importState.mapping;

  const effectiveEntries = buildEffectiveRows();
  importState.importing = true;
  importState.progress = { done: 0, total: effectiveEntries.length, errors: [] };

  const submitBtn = document.querySelector('#modal-root .modal button[type="submit"]');
  if (submitBtn) submitBtn.disabled = true;

  try {
    await loadCommon();

    const tagMap = new Map();
    (state.tags || []).forEach((t) => {
      tagMap.set(normalizeKey(t.name), t.id);
    });

    const existingSkus = new Set(
      (state.materials || []).map((m) => normalizeKey(m.sku)).filter(Boolean)
    );

    let createdTags = 0;
    let createdMaterials = 0;
    let skippedMaterials = 0;

    // 1. Create all missing tags in one bulk request
    if (importState.createMissingTags && tagCol) {
      const missingTags = [];
      const seenMissing = new Set();
      for (const { row } of effectiveEntries) {
        const rawTag = cleanText(row[tagCol]);
        if (!rawTag) continue;
        const key = normalizeKey(rawTag);
        if (!tagMap.has(key) && !seenMissing.has(key)) {
          seenMissing.add(key);
          missingTags.push(rawTag);
        }
      }
      if (missingTags.length > 0) {
        try {
          const res = await api("/api/tags/bulk", {
            method: "POST",
            body: JSON.stringify({ names: missingTags })
          });
          for (const t of res.tags || []) {
            tagMap.set(normalizeKey(t.name), t.id);
          }
          createdTags = res.count || (res.tags || []).length;
        } catch (err) {
          importState.progress.errors.push(`Bulk tag creation failed: ${err.message}`);
        }
      }
    }

    const itemsToCreate = [];
    for (let i = 0; i < effectiveEntries.length; i++) {
      const { row, quantityOverride } = effectiveEntries[i];
      const name = cleanText(row[nameCol]);
      const sku = skuCol ? cleanText(row[skuCol]) : "";
      const rawTag = tagCol ? cleanText(row[tagCol]) : "";

      if (!name) {
        importState.progress.errors.push(`Row ${i + 2}: Missing name.`);
        continue;
      }

      const skuKey = sku ? normalizeKey(sku) : "";
      if (skuKey && importState.skipDuplicatesBySku && existingSkus.has(skuKey)) {
        skippedMaterials++;
        continue;
      }

      const tagId = rawTag ? (tagMap.get(normalizeKey(rawTag)) || "") : "";
      const totalQuantity =
        quantityOverride !== null
          ? Math.max(0, Math.round(quantityOverride))
          : qtyCol
            ? Math.max(0, Math.round(parseNumber(row[qtyCol], 1)))
            : 1;
      const dailyRateCents = rateCol ? Math.max(0, Math.round(parseNumber(row[rateCol], 0) * 100)) : 0;
      const rawWeight = weightCol ? Math.max(0, parseNumber(row[weightCol], 0)) : 0;
      const weightGrams =
        importState.weightUnit === "g"
          ? Math.round(rawWeight)
          : Math.round(rawWeight * 1000);

      itemsToCreate.push({
        name,
        sku,
        tag_id: tagId,
        total_quantity: totalQuantity,
        daily_rate_cents: dailyRateCents,
        weight_grams: weightGrams
      });
      if (skuKey) existingSkus.add(skuKey);
    }

    // 3. Create all materials in one bulk request
    if (itemsToCreate.length > 0) {
      try {
        const res = await api("/api/materials/bulk", {
          method: "POST",
          body: JSON.stringify({ items: itemsToCreate })
        });
        createdMaterials = res.count || (res.created || []).length;
      } catch (err) {
        importState.progress.errors.push(`Bulk material import failed: ${err.message}`);
      }
    }
    importState.progress.done = effectiveEntries.length;

    await renderPage();

    if (importState.progress.errors.length) {
      openImportModal(true);
      toast(
        `Imported ${createdMaterials} materials, ${createdTags} tags (${importState.progress.errors.length} errors).`,
        true
      );
    } else {
      closeModal();
      toast(
        `Imported ${createdMaterials} materials, ${createdTags} tags` +
          (skippedMaterials ? `, ${skippedMaterials} skipped` : "")
      );
    }
  } finally {
    importState.importing = false;
    const btnNow = document.querySelector('#modal-root .modal button[type="submit"]');
    if (btnNow) btnNow.disabled = false;
  }
}

async function runImportFromModal(event) {
  event.preventDefault();
  if (importState.importing) return;

  if (!importState.rows.length) {
    toast("Please upload an XLS file with data first.", true);
    return;
  }

  const { name: nameCol} = importState.mapping;
  if (!nameCol) {
    toast("Please map the Material name column.", true);
    return;
  }

  const scan = scanRowsForDuplicates(importState.rows, importState.mapping);
  console.log("[import] submit scan:", scan, "mergeDuplicates:", importState.mergeDuplicates);

  if (scan.groups.length && importState.mergeDuplicates === null) {
    openDuplicateMergeModal(scan, async () => {
      openImportModal(true);
      await executeImport();
    });
    return;
  }

  await executeImport();
}

function openImportModal(preserveState = false) {
  if (!preserveState) resetImportState();
  openModal(
    "Import materials & tags",
    "Upload an XLS, XLSX, or CSV file and map columns to fields.",
    `<div id="import-modal-body"></div>`,
    "Import data",
    runImportFromModal
  );
  renderImportModalContent();
}

function renderImportPage() {
  $("#content").innerHTML = `
    <section class="panel">
      <div class="panel-header">
        <div>
          <div class="panel-title">Import materials &amp; tags</div>
          <div class="panel-subtitle">Upload a spreadsheet and map its columns in a modal dialog.</div>
        </div>
      </div>
    </section>
  `;
}

document.addEventListener("click", (event) => {
  const target = event.target.closest('[data-action="import-data"], [data-action="open-import-modal"]');
  if (!target) return;
  event.preventDefault();
  openImportModal(false);
});