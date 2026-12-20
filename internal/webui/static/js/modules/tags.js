function renderTagsPage() {
  const query = (state.filter || "").trim().toLowerCase();
  const materialCounts = new Map();
  const caseCounts = new Map();

  state.materials.forEach((m) => {
    if (m.tag_id) materialCounts.set(m.tag_id, (materialCounts.get(m.tag_id) || 0) + 1);
  });
  state.cases.forEach((c) => {
    if (c.tag_id) caseCounts.set(c.tag_id, (caseCounts.get(c.tag_id) || 0) + 1);
  });

  const filteredTags = state.tags.filter((t) => !query || t.name.toLowerCase().includes(query));

  $("#content").innerHTML = `<section class="panel">
    <div class="panel-header">
      <div>
        <div class="panel-title">Tags <span class="nav-count">(${state.tags.length})</span></div>
        <div class="panel-subtitle">Use tags for both materials and cases</div>
      </div>
      <div class="section-tools">
        <input class="search-box" placeholder="⌕  Search tags..." value="${escapeHTML(state.filter || "")}" data-action="set-filter">
      </div>
    </div>
    ${filteredTags.length ? `<div class="table-wrap"><table>
      <thead><tr><th>Tag</th><th>Materials</th><th>Cases</th><th></th></tr></thead>
      <tbody>${filteredTags.map((tag) => `
        <tr>
          <td><strong>${escapeHTML(tag.name)}</strong></td>
          <td>${materialCounts.get(tag.id) || 0}</td>
          <td>${caseCounts.get(tag.id) || 0}</td>
          <td>
            <div class="table-actions">
              <button type="button" class="delete-button" aria-label="Remove ${escapeHTML(tag.name)} tag" data-action="delete-tag" data-id="${escapeHTML(tag.id)}">Remove</button>
            </div>
          </td>
        </tr>`).join("")}</tbody>
    </table></div>` : emptyState("No tags yet", "Add tags such as Lighting or Sound to organize materials and cases.", "Add tag", "add-tag")}
  </section>`;
}