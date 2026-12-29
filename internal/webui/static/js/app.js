async function renderPage() {
  const [title, subtitle] = titles[state.page];
  const headingTitle = state.page === "dashboard"
    ? `Welcome back, ${escapeHTML(state.currentUser?.username || "")}`
    : title;
  $("#breadcrumb-current").textContent = state.selectedEvent ? "Packing list" : title;
  $("#page-heading").innerHTML = state.selectedEvent ? "" : `
    <div><h1>${headingTitle}</h1><p>${subtitle}</p></div>
    <div class="heading-actions">${headingButtons()}</div>`;
  try {
    await loadCommon();
    $("#nav-material-count").textContent = state.materials.length || "";
    if (state.selectedEvent) return await renderPackingList();
    if (state.page === "dashboard") return await renderDashboard();
    if (state.page === "materials") return renderMaterials();
    if (state.page === "cases") return state.selectedCase ? await renderCaseDetail() : renderCases();
    if (state.page === "tags") return renderTagsPage();
    if (state.page === "events") return renderEvents();
    if (state.page === "sets") return state.selectedSet ? await renderSetDetail() : renderSets();
    if (state.page === "documents") return renderDocuments();
    if (state.page === "customers") return renderCustomers();
    if (state.page === "staff") {
      state.staff = await api("/api/staff");
      return renderStaffPage();
    }
    if (state.page === "settings") {
      if (state.currentUser?.role !== "admin") {
        state.page = "dashboard";
        return await renderDashboard();
      }
      return await renderSettingsPage();
    }
    if (state.page === "import") {
      if (state.currentUser?.role !== "admin") {
        state.page = "dashboard";
        return await renderDashboard();
      }
      return await renderImportPage();
    }
    if (state.page === "users") {
      state.users = await api("/api/users");
      return renderUsersPage();
    }
  } catch (error) {
    $("#content").innerHTML = `<section class="panel empty-state"><strong>Couldn’t load your workspace</strong>${escapeHTML(error.message)}<br><br><button class="button button-secondary" data-action="retry">Try again</button></section>`;
  }
}

function headingButtons() {
  if (state.page === "users") return `<button class="button button-primary" data-action="add-user">＋ Add user</button>`;
  if (state.page === "materials" && state.materialTab === "tags") return `<button class="button button-primary" data-action="add-tag">＋ Add tag</button>`;
  if (state.page === "materials") return `<button class="button button-primary" data-action="add-material">＋ Add material</button>`;
  if (state.page === "cases") return `<button class="button button-primary" data-action="add-case">＋ New case</button>`;
  if (state.page === "sets") return `<button class="button button-primary" data-action="add-set">＋ New set</button>`;
  if (state.page === "events") return `<button class="button button-primary" data-action="add-event">＋ New event</button>`;
  if (state.page === "documents") return `${state.currentUser?.role === "admin" ? `<button class="button button-secondary" data-action="edit-document-texts">Settings</button>` : ""}<button class="button button-secondary" data-action="add-quote">＋ New quote</button><button class="button button-primary" data-action="add-invoice">＋ New invoice</button>`;
  if (state.page === "customers") return `<button class="button button-primary" data-action="add-customer">＋ New customer</button>`;
  if (state.page === "staff") return `<button class="button button-primary" data-action="add-staff">＋ Add staff</button>`;
  if (state.page === "tags") return `<button class="button button-primary" data-action="add-tag">＋ Add tag</button>`;
  if (state.page === "settings") return `<button class="button button-primary" data-action="edit-settings">Edit settings</button>`;
  if (state.page === "import") return `<button class="button button-primary" data-action="import-data">Import data</button>`;
  return `<button class="button button-secondary" data-action="add-customer">＋ New customer</button><button class="button button-primary" data-action="add-event">＋ New event</button>`;
}

document.addEventListener("click", (event) => {
  const pageLink = event.target.closest("[data-page]");
  if (pageLink) {
    if (pageLink instanceof HTMLAnchorElement) event.preventDefault();
    setPage(pageLink.dataset.page);
    return;
  }

  if (!event.target.closest(".notification-anchor") && !$("#notification-panel").hidden) {
    $("#notification-panel").hidden = true;
    $("#notification-button").setAttribute("aria-expanded", "false");
  }
  if (!event.target.closest(".account-anchor")) {
    closeAccountMenu();
  }

  const target = event.target.closest("[data-action]");
  if (!target) return;
  const id = target.dataset.id;

  switch (target.dataset.action) {
    case "preview-image":
      if (target.dataset.src) {
        openImageLightbox(target.dataset.src, target.dataset.alt || "");
      }
      break;
    case "mark-notifications-read":
      markNotificationsRead();
      break;
    case "open-notification":
      openNotification(id);
      break;
    case "retry":
      renderPage();
      break;
    case "add-user":
      openUserModal();
      break;
    case "edit-user":
      openUserModal(id);
      break;
    case "add-tag":
      openTagModal();
      break;
    case "add-case":
      openCaseModal();
      break;
    case "open-case":
      state.selectedCase = state.cases.find((c) => c.id === id) || null;
      renderPage();
      break;
    case "close-case":
      state.selectedCase = null;
      renderPage();
      break;
    case "add-customer":
      openCustomerModal();
      break;
    case "edit-settings":
      openSettingsModal();
      break;
    case "edit-customer":
      openCustomerModal((state.customers || []).find((c) => String(c.id) === String(id)) || null);
      break;
    case "delete-customer":
      deleteCustomer(id);
      break;
    case "add-case-material":
      openAddCaseMaterialModal();
      break;
    case "quick-add-case-material":
      quickAddCaseMaterial(id);
      break;
    case "quick-add-packing-item":
      quickAddPackingItem(event.target.closest("[data-event-id]")?.dataset.eventId, id);
      break;
    case "add-event-set":
      event.stopPropagation();
      addEventAssignment("set", id);
      break;
    case "add-event-case":
      event.stopPropagation();
      addEventAssignment("case", id);
      break;
    case "remove-event-set":
      event.stopPropagation();
      removeEventAssignment("set", target.dataset.eventId, target.dataset.lineId);
      break;
    case "remove-event-case":
      event.stopPropagation();
      removeEventAssignment("case", target.dataset.eventId, target.dataset.lineId);
      break;
    case "goto-case": {
      const targetCase = state.cases.find((c) => c.id === event.target.closest("[data-case-id]")?.dataset.caseId);
      if (targetCase) {
        state.selectedEvent = null;
        state.selectedSet = null;
        state.selectedSetItem = null;
        state.selectedCase = targetCase;
        state.page = "cases";
        document.querySelectorAll(".nav-link").forEach((n) => n.classList.toggle("active", n.dataset.page === "cases"));
        renderPage();
      }
      break;
    }
    case "select-case-material":
      state.selectedCaseMaterialID = event.target.closest("[data-material-id]")?.dataset.materialId || null;
      renderPage();
      break;
    case "remove-case-material":
      removeCaseMaterial(event.target.closest("[data-line-id]")?.dataset.lineId);
      break;
    case "edit-case":
      openCaseModal(state.cases.find((c) => c.id === id));
      break;
    case "add-material":
      openMaterialModal();
      break;
    case "edit-material":
      editMaterial(id);
      break;
    case "preview-material-picture":
      previewMaterialPicture(id);
      break;
    case "add-event":
      openEventModal();
      break;
    case "edit-document-texts":
      openDocumentTextSettingsModal();
      break;
    case "add-staff":
      openStaffModal();
      break;
    case "edit-staff":
      openStaffModal(id);
      break;
    case "delete-staff":
      deleteStaffMember(id);
      break;
    case "add-quote":
      openDocumentModal("quote");
      break;
    case "add-invoice":
      openDocumentModal("invoice");
      break;
    case "set-page":
      setPage(target.dataset.page);
      break;
    case "material-tab":
      setMaterialTab(target.dataset.tab);
      break;
    case "delete-material":
      deleteMaterial(id);
      break;
    case "delete-tag":
      deleteTag(id);
      break;
    case "delete-case":
      deleteCase(id);
      break;
    case "delete-event":
      deleteEvent(id);
      break;
    case "delete-document":
      deleteDocument(id);
      break;
    case "open-packing-list":
      openPackingList(target.dataset.eventId);
      break;
    case "invoice-from-event":
      openInvoiceFromEvent(target.dataset.eventId, "invoice");
      break;
    case "quote-from-event":
      openInvoiceFromEvent(target.dataset.eventId, "quote");
      break;
    case "back-to-events":
      state.selectedEvent = null;
      renderPage();
      break;
    case "remove-packing-item":
      event.stopPropagation();
      removePackingItem(target.dataset.eventId, target.dataset.lineId);
      break;
    case "close-modal-backdrop":
      if (event.target === target) closeModal();
      break;
    case "close-modal":
      closeModal();
      break;
    case "remove-line":
      target.closest(".line-editor").remove();
      break;
    case "add-document-line":
      addDocumentLine();
      break;
    case "add-set":
      openSetModal();
      break;
    case "open-set":
      state.selectedEvent = null;
      state.selectedCase = null;
      state.selectedSet = state.sets?.find((s) => s.id === id) || null;
      state.selectedSetItem = null;
      state.page = "sets";
      document.querySelectorAll(".nav-link").forEach((n) => n.classList.toggle("active", n.dataset.page === "sets"));
      renderPage();
      break;
    case "close-set":
      state.selectedSet = null;
      state.selectedSetItem = null;
      renderPage();
      break;
    case "edit-set":
      openSetModal(state.sets?.find((s) => s.id === id));
      break;
    case "delete-set":
      deleteSet(id);
      break;
    case "remove-set-item":
      removeSetItem(event.target.closest("[data-line-id]")?.dataset.lineId);
      break;
    case "quick-add-set-case":
      quickAddSetCase(id);
      break;
    case "quick-add-set-material":
      quickAddSetMaterial(id);
      break;
  }
});

document.addEventListener("input", (event) => {
  if (event.target.matches('[data-action="set-filter"]')) setFilter(event.target.value);
  if (event.target.matches('[data-action="set-tag-filter"]')) {
    state.tagFilter = event.target.value;
    renderPage();
  }
});

document.addEventListener("submit", (event) => {
  const form = event.target.closest('[data-action="add-packing-item"]');
  if (form) addPackingItem(event, form.dataset.eventId);
});

document.addEventListener("keydown", (event) => {
  const packingTarget = event.target.matches?.('[data-action="open-packing-list"]') ? event.target : null;
  if (packingTarget && (event.key === "Enter" || event.key === " ")) {
    event.preventDefault();
    openPackingList(packingTarget.dataset.eventId);
  }
  if (event.key === "Escape") {
    const lightbox = document.getElementById("image-lightbox");
    if (lightbox) {
      lightbox.remove();
      return;
    }
    if (mobileNavigation?.classList.contains("is-open")) {
      closeMobileNavigation(true);
    }
    if (!$("#notification-panel").hidden) {
      $("#notification-panel").hidden = true;
      $("#notification-button").setAttribute("aria-expanded", "false");
      $("#notification-button").focus();
    }
    closeAccountMenu(true);
  }
});