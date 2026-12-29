function renderMaterials() {
  let rows = state.materials.filter((item) =>
    `${item.name} ${item.sku} ${item.tag || ""}`.toLowerCase().includes(state.filter.toLowerCase())
  );
  if (state.tagFilter === "__sort__") {
    rows = [...rows].sort((a, b) => (a.tag || "Untagged").localeCompare(b.tag || "Untagged"));
  } else if (state.tagFilter) {
    rows = rows.filter((item) => (item.tag || "Untagged") === state.tagFilter);
  }
  const tagOptions = [
    `<option value="">All tags</option>`,
    `<option value="__sort__"${state.tagFilter === "__sort__" ? " selected" : ""}>Sort by tag (A–Z)</option>`,
    ...state.tags.map((t) => `<option value="${escapeHTML(t.name)}"${state.tagFilter === t.name ? " selected" : ""}>Tag: ${escapeHTML(t.name)}</option>`)
  ].join("");
  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header"><div><div class="panel-title">All materials <span class="nav-count">(${state.materials.length})</span></div><div class="panel-subtitle">Stock and availability today</div></div>
      <div class="section-tools"><select class="search-box" data-action="set-tag-filter" aria-label="Filter or sort by tag">${tagOptions}</select><input class="search-box" placeholder="⌕  Search materials..." value="${escapeHTML(state.filter)}" data-action="set-filter"></div>
    </div>${rows.length ? materialTable(rows) : emptyState("No matching materials", "Try another search or add an item.", "Add material", "add-material")}</section>`;
}

function materialTabs() {
  return `<div class="material-tabs" role="tablist" aria-label="Material management">
    <button role="tab" aria-selected="${state.materialTab === "materials"}" class="${state.materialTab === "materials" ? "selected" : ""}" data-action="material-tab" data-tab="materials">Materials <span>${state.materials.length}</span></button>
    <button role="tab" aria-selected="${state.materialTab === "tags"}" class="${state.materialTab === "tags" ? "selected" : ""}" data-action="material-tab" data-tab="tags">Tags <span>${state.tags.length}</span></button>
  </div>`;
}

function setMaterialTab(tab) {
  state.materialTab = tab;
  state.filter = "";
  renderPage();
}

function renderTags() {
  const counts = new Map();
  state.materials.forEach((material) => {
    if (material.tag_id) counts.set(material.tag_id, (counts.get(material.tag_id) || 0) + 1);
  });
  $("#content").innerHTML = `${materialTabs()}<section class="panel">
    <div class="panel-header"><div><div class="panel-title">Material tags</div><div class="panel-subtitle">Organize equipment and group invoice lines</div></div></div>
    ${state.tags.length ? `<div class="table-wrap"><table><thead><tr><th>Tag</th><th>Materials</th><th></th></tr></thead><tbody>${state.tags.map((tag) => `<tr><td>${escapeHTML(tag.name)}</td><td>${counts.get(tag.id) || 0}</td><td><div class="table-actions"><button type="button" class="delete-button" aria-label="Remove ${escapeHTML(tag.name)} tag" data-action="delete-tag" data-id="${escapeHTML(tag.id)}">Remove</button></div></td></tr>`).join("")}</tbody></table></div>` : emptyState("No tags yet", "Add tags such as Lighting or Sound to organize materials.", "Add tag", "add-tag")}
  </section>`;
}

function openTagModal() {
  openModal("Add a tag", "Create a tag to classify materials and group invoices.", `<div class="form-grid">${field("Tag name", "name", "text", true, "e.g. Lighting", true)}</div>`, "Add tag", async (event) => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    try {
      await api("/api/tags", { method: "POST", body: JSON.stringify({ name: data.name }) });
      closeModal();
      toast("Tag added");
      await renderPage();
    } catch (error) {
      toast(error.message, true);
    }
  });
}

function editMaterial(materialID) {
  const material = state.materials.find((item) => item.id === materialID);
  if (material) openMaterialModal(material);
}

function previewMaterialPicture(materialID) {
  const material = state.materials.find((item) => item.id === materialID);
  const name = material?.name || "Material picture";
  openModal(
    name,
    material?.sku ? `SKU: ${material.sku}` : "",
    `<div class="picture-lightbox"><img src="/api/materials/${escapeHTML(materialID)}/picture" alt="${escapeHTML(name)}"></div>`,
    null,
    null
  );
}

function openMaterialModal(material = null) {
  const isEdit = Boolean(material);
  const dailyRateValue = isEdit ? String((material.daily_rate_cents || 0) / 100) : "0";
  const weightKgValue = isEdit ? String((material.weight_grams || 0) / 1000) : "0";
  const pictureUrl = isEdit ? `/api/materials/${escapeHTML(material.id)}/picture` : "";
  const safeName = isEdit ? escapeHTML(material.name) : "";

  openModal(
    isEdit ? "Edit material" : "Add a material",
    isEdit ? "Update item details in your rental inventory." : "Add a new item to your rental inventory.",
    `<div class="form-grid">
    ${field("Material name", "name", "text", true, "e.g. LED par light", true, isEdit ? material.name : "")}
    ${field("SKU (optional)", "sku", "text", false, "e.g. LGT-014", false, isEdit ? material.sku : "")}
    <div class="field"><label for="tag_id">Tag</label><select id="tag_id" name="tag_id" class="form-control"><option value="">No tag</option>${state.tags.map((tag) => `<option value="${escapeHTML(tag.id)}"${isEdit && tag.id === material.tag_id ? " selected" : ""}>${escapeHTML(tag.name)}</option>`).join("")}</select></div>
    ${field("Total quantity", "total_quantity", "number", true, "", false, isEdit ? String(material.total_quantity) : "1")}
    ${field("Daily rate (€)", "daily_rate", "number", false, "", false, dailyRateValue)}
    <div class="field"><label for="weight_kg">Weight (kg / unit)</label><input id="weight_kg" name="weight_kg" type="text" inputmode="decimal" class="form-control" placeholder="e.g. 2,5 or 2.5" value="${escapeHTML(weightKgValue)}"></div>
    <div class="field field-full">
      <label for="picture">Picture (max 1, optional)</label>
      ${isEdit && material.has_picture ? `<div class="picture-preview-row"><button type="button" class="picture-preview-btn" data-action="preview-image" data-src="${pictureUrl}" data-alt="${safeName}" aria-label="Enlarge picture of ${safeName}"><img class="material-picture-preview" src="${pictureUrl}" alt="${safeName}"></button><label class="checkbox-inline"><input type="checkbox" name="remove_picture" value="1"> Remove current picture</label></div>` : ""}
      <label for="picture" class="file-dropzone" id="picture-dropzone">
        <input id="picture" name="picture" type="file" accept="image/png,image/jpeg,image/webp,image/gif" class="file-dropzone-input">
        <svg class="file-dropzone-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/></svg>
        <span class="file-dropzone-title" id="picture-dropzone-label">Click to upload or drag &amp; drop</span>
        <span class="file-dropzone-hint">PNG, JPG, WEBP or GIF</span>
      </label>
    </div>
  </div>`,
    isEdit ? "Save changes" : "Add material",
    async (event) => {
      event.preventDefault();
      const form = event.currentTarget;
      const formData = new FormData(form);
      const data = Object.fromEntries(formData);
      const pictureFile = form.querySelector('input[name="picture"]')?.files?.[0];
      const removePicture = formData.get("remove_picture") === "1";
      try {
        const saved = await api(isEdit ? `/api/materials/${material.id}` : "/api/materials", {
          method: isEdit ? "PUT" : "POST",
          body: JSON.stringify({
            name: data.name,
            sku: data.sku,
            tag_id: data.tag_id,
            total_quantity: Number(data.total_quantity),
            daily_rate_cents: Math.round(Number(data.daily_rate || 0) * 100),
            weight_grams: Math.round((Number(String(data.weight_kg || "0").trim().replace(",", ".")) || 0) * 1000)
          })
        });
        if (pictureFile && pictureFile.size > 0) {
          const upload = new FormData();
          upload.append("picture", pictureFile);
          await api(`/api/materials/${saved.id}/picture`, {
            method: "PUT",
            body: upload
          });
        } else if (isEdit && material.has_picture && removePicture) {
          await api(`/api/materials/${saved.id}/picture`, { method: "DELETE" });
        }
        closeModal();
        toast(isEdit ? "Material updated" : "Material added");
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );

  const dropzone = $("#picture-dropzone");
  const fileInput = $("#picture");
  const fileLabel = $("#picture-dropzone-label");
  if (dropzone && fileInput && fileLabel) {
    fileInput.addEventListener("change", () => {
      const file = fileInput.files?.[0];
      fileLabel.textContent = file ? file.name : "Click to upload or drag & drop";
    });
    ["dragenter", "dragover"].forEach((evt) => {
      dropzone.addEventListener(evt, (e) => {
        e.preventDefault();
        dropzone.classList.add("is-dragover");
      });
    });
    ["dragleave", "drop"].forEach((evt) => {
      dropzone.addEventListener(evt, () => dropzone.classList.remove("is-dragover"));
    });
  }
}

function deleteMaterial(materialID) {
  const material = state.materials.find((item) => item.id === materialID);
  const name = material?.name || "this material";
  confirmDeleteModal(
    "Delete material",
    `Delete "${name}"?`,
    `/api/materials/${materialID}`,
    "Material removed",
    "Materials currently used by a packing list cannot be removed."
  );
}

function deleteTag(tagID) {
  const tag = state.tags.find((item) => item.id === tagID);
  const name = tag?.name || "this tag";
  confirmDeleteModal(
    "Delete tag",
    `Delete "${name}"?`,
    `/api/tags/${tagID}`,
    "Tag removed",
    "Assigned materials will become untagged."
  );
}

function openImageLightbox(src, alt = "") {
  const existing = document.getElementById("image-lightbox");
  if (existing) existing.remove();

  const overlay = document.createElement("div");
  overlay.id = "image-lightbox";
  overlay.className = "image-lightbox";
  overlay.setAttribute("role", "dialog");
  overlay.setAttribute("aria-modal", "true");
  overlay.innerHTML = `
    <div class="image-lightbox-backdrop" data-close-lightbox></div>
    <figure class="image-lightbox-content">
      <button type="button" class="image-lightbox-close" aria-label="Close image" data-close-lightbox>&times;</button>
      <img src="${escapeHTML(src)}" alt="${escapeHTML(alt)}">
      ${alt ? `<figcaption>${escapeHTML(alt)}</figcaption>` : ""}
    </figure>
  `;

  const close = () => {
    overlay.remove();
    document.removeEventListener("keydown", onKeyDown, true);
  };
  const onKeyDown = (e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      close();
    }
  };

  overlay.addEventListener("click", (e) => {
    e.stopPropagation();
    if (e.target.hasAttribute("data-close-lightbox")) close();
  });
  document.addEventListener("keydown", onKeyDown, true);
  document.body.appendChild(overlay);
}

document.addEventListener("click", (event) => {
  const target = event.target.closest('[data-action="preview-image"]');
  if (!target) return;
  event.preventDefault();
  event.stopPropagation();
  if (target.dataset.src) {
    openImageLightbox(target.dataset.src, target.dataset.alt || "");
  }
});

function confirmDeleteModal(title, message, endpoint, successMessage, note = "") {
  openModal(
    title,
    "This action cannot be undone.",
    `<p style="margin:0">${escapeHTML(message)}</p>${note ? `<p class="muted" style="margin:8px 0 0;font-size:12px">Note: ${escapeHTML(note)}</p>` : ""}`,
    "Remove",
    async (event) => {
      event.preventDefault();
      try {
        await api(endpoint, { method: "DELETE" });
        closeModal();
        toast(successMessage);
        await renderPage();
      } catch (error) {
        toast(error.message, true);
      }
    }
  );

  const dropzone = $("#picture-dropzone");
  const fileInput = $("#picture");
  const fileLabel = $("#picture-dropzone-label");
  if (dropzone && fileInput && fileLabel) {
    fileInput.addEventListener("change", () => {
      const file = fileInput.files?.[0];
      fileLabel.textContent = file ? file.name : "Click to upload or drag & drop";
    });
    ["dragenter", "dragover"].forEach((evt) => {
      dropzone.addEventListener(evt, (e) => {
        e.preventDefault();
        dropzone.classList.add("is-dragover");
      });
    });
    ["dragleave", "drop"].forEach((evt) => {
      dropzone.addEventListener(evt, () => dropzone.classList.remove("is-dragover"));
    });
  }
}