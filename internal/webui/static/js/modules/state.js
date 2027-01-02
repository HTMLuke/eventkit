const state = {
  page: "dashboard",
  events: [],
  materials: [],
  cases: [],
  tags: [],
  documents: [],
  users: [],
  currentUser: null,
  selectedEvent: null,
  selectedCase: null,
  selectedCaseMaterialID: null,
  selectedSet: null,
  selectedSetItem: null,
  filter: "",
  tagFilter: "",
  caseMaterialSearch: "",
  eventMaterialSearch: "",
  tagTab: "all",
  sets: [],
  caseShowAssigned: document.cookie.split("; ").some((c) => c === "eventkit_case_show_assigned=true"),
  materialTab: "materials",
  readNotifications: new Set(),
  customers: [],
  selectedCustomer: null,
  customerFilter: "",
  staff: [],
};

const titles = {
  dashboard: ["Overview", "Here’s your event operation at a glance."],
  materials: ["Materials", "Keep track of your rental inventory and availability."],
  cases: ["Cases", "Manage transport and storage cases with 6-digit IDs."],
  sets: ["Sets", "Bundle cases and individual materials under one name"],
  events: ["Events & packing", "Plan upcoming jobs and build the packing lists."],
  documents: ["Quotes & invoices", "Create customer documents and export UBL XML."],
  customers: ["Customers", "Manage your customer database and their billing addresses."],
  staff: ["Staff", "Manage internal users and external crew without an account."],
  users: ["Users and access", "Manage user accounts and their workspace access."],
  tags: ["Tags", "Organize materials and cases with shared tags."],
  settings: ["Workspace settings", "Organization details and EN 16931 billing defaults."],
  import: ["Import data", "Upload and map XLS/XLSX/CSV files to import materials, cases, events, and customers."]
};

const $ = (selector) => document.querySelector(selector);
const { escapeHTML, setCSRFToken } = window.Eventkit;

const formatDate = (iso) => {
  if (!iso || !/^\d{4}-\d{2}-\d{2}/.test(iso)) return iso || "";
  const [y, m, d] = iso.slice(0, 10).split("-");
  const fmt = state.settings?.billing?.date_format || "dd/mm/yyyy";
  if (fmt === "dd.mm.yyyy") return `${d}.${m}.${y}`;
  if (fmt === "mm/dd/yyyy") return `${m}/${d}/${y}`;
  if (fmt === "yyyy-mm-dd") return `${y}-${m}-${d}`;
  return `${d}/${m}/${y}`;
};

const formatTime = (hhmm) => hhmm || "";

const money = (cents, currency = "EUR") => new Intl.NumberFormat(undefined, {
  style: "currency", currency, maximumFractionDigits: 2
}).format((cents || 0) / 100);

const date = (value) => new Date(`${value}T12:00:00`);
const shortDate = (value) => date(value).toLocaleDateString(undefined, { day: "2-digit", month: "short" });
const monthDay = (value) => ({
  day: date(value).toLocaleDateString(undefined, { day: "2-digit" }),
  month: date(value).toLocaleDateString(undefined, { month: "short" })
});

const api = (url, options = {}) => window.Eventkit.api(url, options, {
  onUnauthorized: () => window.location.replace("/login.html?expired=1")
});

function toast(message, error = false) {
  const el = $("#toast");
  el.textContent = message;
  el.className = `toast show${error ? " error" : ""}`;
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => { el.className = "toast"; }, 2800);
}

async function loadCommon() {
  const [materials, events, documents, tags, cases, sets, customers] = await Promise.all([
    api("/api/materials/grouped"),
    api("/api/events"),
    api("/api/documents"),
    api("/api/tags"),
    api("/api/cases"),
    api("/api/sets"),
    api("/api/customers")
  ]);
  state.materials = materials;
  state.events = events;
  state.documents = documents;
  state.tags = tags;
  state.cases = cases;
  state.sets = sets;
  state.customers = customers;
  updateNotifications();
}