const THEME_KEY = "ansambl.theme";

const state = {
  snapshot: null,
  activeTab: "launch",
  search: "",
  selected: null, // { type: "preset" | "playbook" | "just", id: string }
  tagsByPath: new Map(),
  form: createEmptyForm(),
  extraVarsOpen: false,
  preview: null,
  previewError: "",
  previewSeq: 0,
  previewTimer: null,
  toastTimer: null,
  history: [],
  historyLoaded: false,
  pendingConfirmAction: null,
  run: {
    current: null,
    lastSeq: 0,
    stopSent: false,
    eventSource: null,
    reconnectTimer: null,
    timerInterval: null,
    autoScroll: true,
    renderedSeqs: new Set(),
  },
};

function createEmptyForm() {
  return {
    kind: "playbook",
    playbook: "",
    limit: "",
    tags: [],
    skipTags: [],
    check: false,
    diff: false,
    verbosity: 0,
    extraVars: [], // [{ key: "", value: "" }]
    recipe: "",
    justParamValues: {}, // { paramName: string }
    justExtraArgs: "",
    presetId: "",
    presetName: "",
    dangerous: false,
  };
}

const els = {
  repoName: document.getElementById("repo-name"),
  runStatusPill: document.getElementById("run-status-pill"),
  runStatusText: document.getElementById("run-status-text"),
  outputTabDot: document.getElementById("output-tab-dot"),
  btnRefresh: document.getElementById("btn-refresh"),
  refreshLabel: document.getElementById("refresh-label"),
  btnTheme: document.getElementById("btn-theme"),
  themeLabel: document.getElementById("theme-label"),
  btnKeys: document.getElementById("btn-keys"),
  sidebar: document.getElementById("sidebar"),
  sidebarToggle: document.getElementById("sidebar-toggle"),
  search: document.getElementById("sidebar-search"),
  listPresets: document.getElementById("list-presets"),
  listPlaybooks: document.getElementById("list-playbooks"),
  listJust: document.getElementById("list-just"),
  countPresets: document.getElementById("count-presets"),
  countPlaybooks: document.getElementById("count-playbooks"),
  countJust: document.getElementById("count-just"),
  tabButtons: Array.from(document.querySelectorAll(".tab-btn")),
  tabIndicator: document.getElementById("tab-indicator"),
  panels: {
    launch: document.getElementById("panel-launch"),
    output: document.getElementById("panel-output"),
    history: document.getElementById("panel-history"),
  },
  diagnosticsWrap: document.getElementById("diagnostics-wrap"),
  diagnosticsToggle: document.getElementById("diagnostics-toggle"),
  diagnosticsBody: document.getElementById("diagnostics-body"),
  diagnosticsCount: document.getElementById("diagnostics-count"),
  diagnosticsList: document.getElementById("diagnostics-list"),
  launchBuilder: document.getElementById("launch-builder"),
  inventoryToggle: document.getElementById("inventory-toggle"),
  inventoryBody: document.getElementById("inventory-body"),
  inventorySummary: document.getElementById("inventory-summary"),
  repoMeta: document.getElementById("repo-meta"),
  inventoryGrid: document.getElementById("inventory-grid"),
  previewBar: document.getElementById("preview-bar"),
  previewNoticeWrap: document.getElementById("preview-notice-wrap"),
  previewNotice: document.getElementById("preview-notice"),
  previewCmd: document.getElementById("preview-cmd"),
  btnCopy: document.getElementById("btn-copy"),
  btnSavePreset: document.getElementById("btn-save-preset"),
  btnRun: document.getElementById("btn-run"),
  confirmModal: document.getElementById("confirm-modal"),
  confirmModalClose: document.getElementById("confirm-modal-close"),
  confirmModalCmd: document.getElementById("confirm-modal-cmd"),
  confirmCancel: document.getElementById("confirm-cancel"),
  confirmProceed: document.getElementById("confirm-proceed"),
  savePresetModal: document.getElementById("save-preset-modal"),
  savePresetTitle: document.getElementById("save-preset-title"),
  savePresetClose: document.getElementById("save-preset-close"),
  savePresetForm: document.getElementById("save-preset-form"),
  presetNameInput: document.getElementById("preset-name-input"),
  presetDescInput: document.getElementById("preset-desc-input"),
  presetDangerInput: document.getElementById("preset-danger-input"),
  savePresetError: document.getElementById("save-preset-error"),
  btnExportFromModal: document.getElementById("btn-export-from-modal"),
  savePresetCancel: document.getElementById("save-preset-cancel"),
  savePresetSubmit: document.getElementById("save-preset-submit"),
  exportModal: document.getElementById("export-modal"),
  exportModalClose: document.getElementById("export-modal-close"),
  exportModalDone: document.getElementById("export-modal-done"),
  exportYamlPre: document.getElementById("export-yaml-pre"),
  btnCopyYaml: document.getElementById("btn-copy-yaml"),
  historyCount: document.getElementById("history-count"),
  btnHistoryRefresh: document.getElementById("btn-history-refresh"),
  historyContainer: document.getElementById("history-container"),
  keysModal: document.getElementById("keys-modal"),
  keysModalClose: document.getElementById("keys-modal-close"),
  toast: document.getElementById("toast"),
  outputEmpty: document.getElementById("output-empty"),
  outputView: document.getElementById("output-view"),
  outStatusBadge: document.getElementById("out-status-badge"),
  outTarget: document.getElementById("out-target"),
  outExitBadge: document.getElementById("out-exit-badge"),
  outDuration: document.getElementById("out-duration"),
  outCommand: document.getElementById("out-command"),
  btnStop: document.getElementById("btn-stop"),
  btnRerunOutput: document.getElementById("btn-rerun-output"),
  recapWrap: document.getElementById("recap-wrap"),
  recapPills: document.getElementById("recap-pills"),
  recapHosts: document.getElementById("recap-hosts"),
  logScroll: document.getElementById("log-scroll"),
  logLines: document.getElementById("log-lines"),
  btnJumpBottom: document.getElementById("btn-jump-bottom"),
};

/* Theme */

function initTheme() {
  const saved = localStorage.getItem(THEME_KEY);
  const media = window.matchMedia?.("(prefers-color-scheme: light)");
  const initial = saved === "latte" || saved === "frappe" ? saved : media?.matches ? "latte" : "frappe";
  applyTheme(initial, false);

  media?.addEventListener?.("change", (ev) => {
    if (!localStorage.getItem(THEME_KEY)) {
      applyTheme(ev.matches ? "latte" : "frappe", false);
    }
  });
}

function applyTheme(theme, persist = true) {
  document.documentElement.dataset.theme = theme;
  els.themeLabel.textContent = theme === "latte" ? "Latte" : "Frappe";
  if (persist) localStorage.setItem(THEME_KEY, theme);
}

function toggleTheme() {
  const current = document.documentElement.dataset.theme === "latte" ? "latte" : "frappe";
  applyTheme(current === "latte" ? "frappe" : "latte", true);
}

/* Tabs & Disclosures */

function positionTabIndicator() {
  const activeBtn = els.tabButtons.find((btn) => btn.dataset.tab === state.activeTab);
  if (!activeBtn) return;
  const barRect = activeBtn.parentElement.getBoundingClientRect();
  const btnRect = activeBtn.getBoundingClientRect();
  els.tabIndicator.style.setProperty("--tab-x", `${btnRect.left - barRect.left}px`);
  els.tabIndicator.style.setProperty("--tab-w", `${btnRect.width}`);
}

function setActiveTab(tabName) {
  if (!els.panels[tabName]) return;
  state.activeTab = tabName;
  for (const btn of els.tabButtons) {
    const active = btn.dataset.tab === tabName;
    btn.classList.toggle("is-active", active);
    btn.setAttribute("aria-selected", String(active));
  }
  for (const [name, panel] of Object.entries(els.panels)) {
    const active = name === tabName;
    panel.hidden = !active;
    if (active) {
      panel.classList.add("is-entering");
      requestAnimationFrame(() => panel.classList.remove("is-entering"));
    }
  }
  positionTabIndicator();
  if (tabName === "history") {
    fetchHistory();
  }
}

function bindDisclosure(trigger, body) {
  trigger.addEventListener("click", () => {
    const open = trigger.getAttribute("aria-expanded") === "true";
    trigger.setAttribute("aria-expanded", String(!open));
    body.classList.toggle("is-open", !open);
  });
}

function openModal(backdrop, open, focusEl) {
  backdrop.hidden = !open;
  if (open && focusEl) focusEl.focus();
}

function showToast(message) {
  clearTimeout(state.toastTimer);
  els.toast.textContent = message;
  els.toast.hidden = false;
  requestAnimationFrame(() => els.toast.classList.add("is-visible"));
  state.toastTimer = setTimeout(() => {
    els.toast.classList.remove("is-visible");
    setTimeout(() => {
      if (!els.toast.classList.contains("is-visible")) {
        els.toast.hidden = true;
      }
    }, 180);
  }, 2400);
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = String(text);
  return node;
}

/* Discovery & Selection */

async function fetchDiscovery(refresh = false) {
  els.btnRefresh.disabled = true;
  els.refreshLabel.textContent = refresh ? "Refreshing…" : "Loading…";
  try {
    const res = await fetch(refresh ? "/api/discovery/refresh" : "/api/discovery", {
      method: refresh ? "POST" : "GET",
      headers: { Accept: "application/json" },
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const snap = await res.json();
    state.snapshot = snap;
    if (refresh) state.tagsByPath.clear();
    ensureDefaultSelection();
    renderAll();
  } catch (err) {
    renderError(`Failed to load discovery snapshot: ${err.message}`);
  } finally {
    els.btnRefresh.disabled = false;
    els.refreshLabel.textContent = "Refresh";
  }
}

function allPresets(snap) {
  if (!snap?.presets) return [];
  return [...(snap.presets.project || []), ...(snap.presets.local || [])];
}

function findPlaybook(path) {
  return (state.snapshot?.playbooks || []).find((p) => p.path === path) || null;
}

function findPreset(id) {
  return allPresets(state.snapshot).find((p) => p.id === id) || null;
}

function findJustRecipe(name) {
  return (state.snapshot?.just_recipes || []).find((r) => r.name === name) || null;
}

function ensureDefaultSelection() {
  const snap = state.snapshot;
  if (!snap) return;

  if (state.selected && hasSelection(state.selected)) {
    return;
  }
  if (snap.playbooks?.length > 0) {
    applyPlaybookSelection(snap.playbooks[0].path);
    return;
  }
  const presets = allPresets(snap);
  if (presets.length > 0) {
    applyPresetSelection(presets[0].id);
    return;
  }
  if (snap.just_recipes?.length > 0) {
    applyJustSelection(snap.just_recipes[0].name);
    return;
  }
  state.selected = null;
  state.form = createEmptyForm();
}

function hasSelection(sel) {
  if (sel.type === "playbook") return Boolean(findPlaybook(sel.id));
  if (sel.type === "preset") return Boolean(findPreset(sel.id));
  if (sel.type === "just") return Boolean(findJustRecipe(sel.id));
  return false;
}

function applyPlaybookSelection(relPath) {
  const pb = findPlaybook(relPath);
  if (!pb) return;
  state.selected = { type: "playbook", id: pb.path };
  state.form = createEmptyForm();
  state.form.kind = "playbook";
  state.form.playbook = pb.path;
  state.form.limit = pb.default_limit || state.snapshot?.config?.default_limit || "";
  state.form.dangerous = Boolean(pb.dangerous);
  state.extraVarsOpen = false;
  loadPlaybookTags(pb.path);
  schedulePreview(true);
}

function applyPresetSelection(id) {
  const preset = findPreset(id);
  if (!preset) return;
  state.selected = { type: "preset", id: preset.id };
  state.form = createEmptyForm();
  state.form.presetId = preset.id;
  state.form.presetName = preset.name;
  state.form.dangerous = Boolean(preset.dangerous);

  if (preset.kind === "just") {
    state.form.kind = "just";
    state.form.recipe = preset.recipe;
    const recipe = findJustRecipe(preset.recipe);
    const args = preset.just_args || [];
    const paramValues = {};
    const extras = [];
    if (recipe?.parameters?.length) {
      recipe.parameters.forEach((p, idx) => {
        paramValues[p.name] = idx < args.length ? args[idx] : p.default || "";
      });
      if (args.length > recipe.parameters.length) {
        extras.push(...args.slice(recipe.parameters.length));
      }
    } else {
      extras.push(...args);
    }
    state.form.justParamValues = paramValues;
    state.form.justExtraArgs = extras.join(" ");
  } else {
    state.form.kind = "playbook";
    state.form.playbook = preset.playbook;
    const pb = findPlaybook(preset.playbook);
    state.form.limit = preset.limit || pb?.default_limit || state.snapshot?.config?.default_limit || "";
    state.form.tags = [...(preset.tags || [])];
    state.form.skipTags = [...(preset.skip_tags || [])];
    state.form.check = Boolean(preset.check);
    state.form.diff = Boolean(preset.diff);
    state.form.verbosity = Number(preset.verbosity || 0);
    state.form.extraVars = Object.entries(preset.extra_vars || {}).map(([key, value]) => ({
      key,
      value: String(value),
    }));
    state.form.dangerous = Boolean(preset.dangerous || pb?.dangerous);
    state.extraVarsOpen = state.form.extraVars.length > 0;
    loadPlaybookTags(preset.playbook);
  }
  schedulePreview(true);
}

function applyJustSelection(name) {
  const recipe = findJustRecipe(name);
  if (!recipe) return;
  state.selected = { type: "just", id: recipe.name };
  state.form = createEmptyForm();
  state.form.kind = "just";
  state.form.recipe = recipe.name;
  const values = {};
  for (const p of recipe.parameters || []) {
    values[p.name] = p.default || "";
  }
  state.form.justParamValues = values;
  state.form.justExtraArgs = "";
  schedulePreview(true);
}

function selectItem(type, id) {
  if (type === "playbook") applyPlaybookSelection(id);
  else if (type === "preset") applyPresetSelection(id);
  else if (type === "just") applyJustSelection(id);

  els.sidebar.classList.remove("is-open");
  els.sidebarToggle.setAttribute("aria-expanded", "false");
  setActiveTab("launch");
  renderSidebar();
  renderLaunchBuilder();
  renderInventoryAndMeta();
}

async function loadPlaybookTags(relPath) {
  if (!relPath) return;
  const cached = state.tagsByPath.get(relPath);
  if (cached && !cached.loading) return;

  state.tagsByPath.set(relPath, { loading: true, tags: [], error: "" });
  if (state.form.kind === "playbook" && state.form.playbook === relPath) {
    renderTagsSection();
  }

  try {
    const res = await fetch(`/api/playbooks/tags?path=${encodeURIComponent(relPath)}`, {
      headers: { Accept: "application/json" },
    });
    const data = await res.json();
    if (!res.ok) {
      state.tagsByPath.set(relPath, {
        loading: false,
        tags: [],
        error: data.error || `HTTP ${res.status}`,
      });
    } else {
      state.tagsByPath.set(relPath, {
        loading: false,
        tags: data.tags || [],
        source: data.source || "",
        error: data.error || "",
      });
    }
  } catch (err) {
    state.tagsByPath.set(relPath, { loading: false, tags: [], error: err.message });
  }

  if (state.form.kind === "playbook" && state.form.playbook === relPath) {
    renderTagsSection();
  }
}

/* Preview API */

function buildRunRequestPayload() {
  const f = state.form;
  if (f.kind === "just") {
    const recipe = findJustRecipe(f.recipe);
    const args = [];
    if (recipe?.parameters?.length) {
      for (const p of recipe.parameters) {
        const val = (f.justParamValues[p.name] ?? "").trim();
        if (val !== "") args.push(val);
      }
    }
    const extraTokens = splitSimpleArgs(f.justExtraArgs);
    args.push(...extraTokens);
    return {
      kind: "just",
      recipe: f.recipe,
      just_args: args,
      preset_id: f.presetId || undefined,
      dangerous: f.dangerous || undefined,
    };
  }

  const extraVars = {};
  for (const row of f.extraVars) {
    const k = row.key.trim();
    if (k !== "") extraVars[k] = row.value;
  }

  return {
    kind: "playbook",
    playbook: f.playbook,
    limit: f.limit.trim() || undefined,
    tags: f.tags.length ? [...f.tags] : undefined,
    skip_tags: f.skipTags.length ? [...f.skipTags] : undefined,
    check: f.check,
    diff: f.diff,
    verbosity: f.verbosity,
    extra_vars: Object.keys(extraVars).length ? extraVars : undefined,
    preset_id: f.presetId || undefined,
    dangerous: f.dangerous || undefined,
  };
}

function splitSimpleArgs(raw) {
  const trimmed = (raw || "").trim();
  if (!trimmed) return [];
  return trimmed.split(/\s+/).filter(Boolean);
}

function schedulePreview(immediate = false) {
  clearTimeout(state.previewTimer);
  if (!state.selected) {
    state.preview = null;
    state.previewError = "";
    renderPreviewBar();
    return;
  }
  const run = () => fetchPreview();
  if (immediate) run();
  else state.previewTimer = setTimeout(run, 120);
}

async function fetchPreview() {
  const seq = ++state.previewSeq;
  const payload = buildRunRequestPayload();

  try {
    const res = await fetch("/api/preview", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
      },
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (seq !== state.previewSeq) return;
    if (!res.ok) {
      state.preview = null;
      state.previewError = data.error || `Validation failed (HTTP ${res.status})`;
    } else {
      state.preview = data;
      state.previewError = "";
    }
  } catch (err) {
    if (seq !== state.previewSeq) return;
    state.preview = null;
    state.previewError = err.message;
  }
  renderPreviewBar();
}

/* Limit Helpers */

function getLimitTokens() {
  return state.form.limit
    .split(":")
    .map((s) => s.trim())
    .filter(Boolean);
}

function isTokenInLimit(token) {
  return getLimitTokens().includes(token);
}

function toggleLimitToken(token) {
  const tokens = getLimitTokens();
  const idx = tokens.indexOf(token);
  if (idx >= 0) {
    tokens.splice(idx, 1);
  } else {
    if (tokens.length === 1 && tokens[0] === "all" && token !== "all") {
      tokens.splice(0, 1, token);
    } else {
      tokens.push(token);
    }
  }
  state.form.limit = tokens.join(":");
  const limitInput = document.getElementById("field-limit");
  if (limitInput) limitInput.value = state.form.limit;
  syncLimitChips();
  renderInventoryAndMeta();
  schedulePreview(true);
}

function syncLimitChips() {
  for (const btn of document.querySelectorAll("[data-limit-token]")) {
    const active = isTokenInLimit(btn.dataset.limitToken);
    btn.classList.toggle("is-active", active);
    btn.setAttribute("aria-pressed", String(active));
  }
}

/* Renderers */

function renderAll() {
  const snap = state.snapshot;
  if (!snap) return;

  els.repoName.textContent = snap.repo?.name || "repository";
  document.title = `ansambl · ${snap.repo?.name || "repo"}`;

  renderDiagnostics();
  renderSidebar();
  renderLaunchBuilder();
  renderInventoryAndMeta();
  renderPreviewBar();
}

function renderDiagnostics() {
  const diags = state.snapshot?.diagnostics || [];
  els.diagnosticsWrap.hidden = diags.length === 0;
  els.diagnosticsCount.textContent = String(diags.length);
  els.diagnosticsList.replaceChildren();

  for (const d of diags) {
    const li = el("li", "diag-item");
    const levelBadge = el(
      "span",
      `badge ${d.level === "error" ? "badge-danger" : "badge-warn"} mono`,
      d.source || d.level,
    );
    li.append(levelBadge, el("span", "", d.message));
    els.diagnosticsList.append(li);
  }
}

function renderSidebar() {
  const snap = state.snapshot;
  if (!snap) return;
  const q = state.search.trim().toLowerCase();

  const presets = allPresets(snap).filter((p) =>
    matchesQuery(q, p.name, p.description, p.playbook, p.recipe),
  );
  const playbooks = (snap.playbooks || []).filter((p) =>
    matchesQuery(q, p.name, p.path, p.description, ...(p.hosts || [])),
  );
  const recipes = (snap.just_recipes || []).filter((r) => matchesQuery(q, r.name, r.doc));

  els.countPresets.textContent = String(presets.length);
  els.countPlaybooks.textContent = String(playbooks.length);
  els.countJust.textContent = String(recipes.length);

  renderNavList(
    els.listPresets,
    presets,
    (p) => ({
      selected: state.selected?.type === "preset" && state.selected.id === p.id,
      label: p.name,
      badge: p.source === "local" ? "local" : p.kind === "just" ? "just" : p.check ? "check" : "",
      danger: p.dangerous,
      onClick: () => selectItem("preset", p.id),
    }),
    "No presets",
  );

  renderNavList(
    els.listPlaybooks,
    playbooks,
    (p) => ({
      selected: state.selected?.type === "playbook" && state.selected.id === p.path,
      label: p.name,
      mono: true,
      badge: p.dangerous ? "danger" : "",
      danger: p.dangerous,
      onClick: () => selectItem("playbook", p.path),
    }),
    "No playbooks",
  );

  renderNavList(
    els.listJust,
    recipes,
    (r) => ({
      selected: state.selected?.type === "just" && state.selected.id === r.name,
      label: r.name,
      mono: true,
      badge: r.private ? "private" : "",
      onClick: () => selectItem("just", r.name),
    }),
    snap.repo?.justfile ? "No matching recipes" : "No justfile",
  );
}

function renderNavList(container, items, mapItem, emptyText) {
  container.replaceChildren();
  if (items.length === 0) {
    container.append(el("li", "nav-empty", emptyText));
    return;
  }
  for (const raw of items) {
    const item = mapItem(raw);
    const li = document.createElement("li");
    const btn = el("button", `nav-item${item.selected ? " is-selected" : ""}`);
    btn.type = "button";
    btn.setAttribute("role", "option");
    btn.setAttribute("aria-selected", String(item.selected));
    btn.append(el("span", `nav-item-label${item.mono ? " mono" : ""}`, item.label));
    if (item.badge) {
      btn.append(el("span", `badge${item.danger ? " badge-danger" : ""} mono`, item.badge));
    }
    btn.addEventListener("click", item.onClick);
    li.append(btn);
    container.append(li);
  }
}

function renderLaunchBuilder() {
  els.launchBuilder.replaceChildren();
  if (!state.selected) {
    const empty = el("div", "empty-state");
    empty.append(
      el("p", "empty-title", "No targets discovered"),
      el("p", "empty-sub", "Add a playbook under playbooks/*.yml or a justfile to get started."),
    );
    els.launchBuilder.append(empty);
    return;
  }

  if (state.form.kind === "just") {
    renderJustBuilder();
  } else {
    renderPlaybookBuilder();
  }
}

function renderPlaybookBuilder() {
  const pb = findPlaybook(state.form.playbook);
  const inv = state.snapshot?.inventory || { available: false, groups: [], hosts: [] };

  const header = el("div", "target-header");
  const titleRow = el("div", "target-title-row");
  titleRow.append(el("h1", "target-title mono", state.form.playbook));
  for (const h of pb?.hosts || []) {
    titleRow.append(el("span", "badge mono", `hosts: ${h}`));
  }
  if (state.form.presetName) {
    titleRow.append(el("span", "badge badge-accent", `preset: ${state.form.presetName}`));
  }
  if (state.form.dangerous || pb?.dangerous) {
    titleRow.append(el("span", "badge badge-danger", "dangerous"));
  }

  const headerActions = buildTargetHeaderActions(() => {
    if (state.selected?.type === "preset") applyPresetSelection(state.selected.id);
    else applyPlaybookSelection(state.form.playbook);
    renderLaunchBuilder();
    renderInventoryAndMeta();
  });

  header.append(titleRow, headerActions);
  els.launchBuilder.append(header);

  const desc = pb?.description || findPreset(state.form.presetId)?.description;
  if (desc) {
    els.launchBuilder.append(el("p", "target-desc", desc));
  }

  const sections = el("div", "form-sections");

  // 1. Hosts & Groups
  const limitControl = el("div", "form-control-stack");
  if (inv.available && inv.groups.length > 0) {
    const groupRow = el("div", "chip-row");
    for (const g of inv.groups) {
      const btn = el("button", `chip-btn mono${isTokenInLimit(g.name) ? " is-active" : ""}`, g.name);
      btn.type = "button";
      btn.dataset.limitToken = g.name;
      btn.setAttribute("aria-pressed", String(isTokenInLimit(g.name)));
      btn.addEventListener("click", () => toggleLimitToken(g.name));
      groupRow.append(btn);
    }
    limitControl.append(groupRow);
  }

  const limitInputRow = el("div", "input-inline");
  const limitInput = el("input", "text-input mono");
  limitInput.id = "field-limit";
  limitInput.type = "text";
  limitInput.placeholder = "--limit pattern (e.g. webservers:!web-02)";
  limitInput.value = state.form.limit;
  limitInput.spellcheck = false;
  limitInput.addEventListener("input", () => {
    state.form.limit = limitInput.value;
    syncLimitChips();
    renderInventoryAndMeta();
    schedulePreview(false);
  });
  const clearLimitBtn = el("button", "btn-ghost", "Clear");
  clearLimitBtn.type = "button";
  clearLimitBtn.addEventListener("click", () => {
    state.form.limit = "";
    limitInput.value = "";
    syncLimitChips();
    renderInventoryAndMeta();
    schedulePreview(true);
  });
  limitInputRow.append(limitInput, clearLimitBtn);
  limitControl.append(limitInputRow);

  sections.append(formRow("Hosts & Groups", limitControl));

  // 2. Tags
  const tagsSlot = el("div", "form-control-stack");
  tagsSlot.id = "tags-control-slot";
  sections.append(formRow("Tags", tagsSlot));

  // 3. Options (--check, --diff, verbosity)
  const optionsBar = el("div", "options-bar");
  optionsBar.append(
    buildToggleSwitch("--check", state.form.check, (checked) => {
      state.form.check = checked;
      schedulePreview(true);
    }),
    buildToggleSwitch("--diff", state.form.diff, (checked) => {
      state.form.diff = checked;
      schedulePreview(true);
    }),
    buildVerbosityControl(),
  );
  sections.append(formRow("Options", optionsBar));

  els.launchBuilder.append(sections);

  // 4. Extra Vars (collapsible 0fr -> 1fr)
  els.launchBuilder.append(buildExtraVarsSection());

  renderTagsSection();
}

function renderTagsSection() {
  const slot = document.getElementById("tags-control-slot");
  if (!slot) return;
  slot.replaceChildren();

  const tagState = state.tagsByPath.get(state.form.playbook);
  if (!tagState || tagState.loading) {
    slot.append(el("span", "muted mono", "discovering tags…"));
    return;
  }
  if (tagState.error) {
    slot.append(el("span", "badge badge-warn", tagState.error));
    return;
  }

  const allTags = Array.from(
    new Set([...(tagState.tags || []), ...state.form.tags, ...state.form.skipTags]),
  ).sort();

  if (allTags.length === 0) {
    slot.append(el("span", "muted", "No tags discovered in this playbook"));
    return;
  }

  const includeRow = el("div", "chip-row");
  for (const tag of allTags) {
    const active = state.form.tags.includes(tag);
    const btn = el("button", `chip-btn mono${active ? " is-active" : ""}`, tag);
    btn.type = "button";
    btn.setAttribute("aria-pressed", String(active));
    btn.addEventListener("click", () => {
      toggleArrayItem(state.form.tags, tag);
      removeArrayItem(state.form.skipTags, tag);
      renderTagsSection();
      schedulePreview(true);
    });
    includeRow.append(btn);
  }
  slot.append(includeRow);

  slot.append(el("div", "sub-label", "Skip tags (--skip-tags)"));
  const skipRow = el("div", "chip-row");
  for (const tag of allTags) {
    const skipped = state.form.skipTags.includes(tag);
    const btn = el("button", `chip-btn mono${skipped ? " is-skip" : ""}`, `!${tag}`);
    btn.type = "button";
    btn.setAttribute("aria-pressed", String(skipped));
    btn.addEventListener("click", () => {
      toggleArrayItem(state.form.skipTags, tag);
      removeArrayItem(state.form.tags, tag);
      renderTagsSection();
      schedulePreview(true);
    });
    skipRow.append(btn);
  }
  slot.append(skipRow);
}

function buildToggleSwitch(labelText, initialChecked, onChange) {
  const label = el("label", "toggle-switch");
  const input = document.createElement("input");
  input.type = "checkbox";
  input.checked = initialChecked;
  input.addEventListener("change", () => onChange(input.checked));
  const track = el("span", "switch-track");
  track.setAttribute("aria-hidden", "true");
  label.append(input, track, el("span", "mono", labelText));
  return label;
}

function buildVerbosityControl() {
  const wrap = el("div", "segmented");
  wrap.setAttribute("role", "group");
  wrap.setAttribute("aria-label", "Verbosity");

  const labels = ["0", "-v", "-vv", "-vvv", "-vvvv"];
  labels.forEach((txt, level) => {
    const btn = el("button", `seg-btn mono${state.form.verbosity === level ? " is-active" : ""}`, txt);
    btn.type = "button";
    btn.setAttribute("aria-pressed", String(state.form.verbosity === level));
    btn.addEventListener("click", () => {
      state.form.verbosity = level;
      for (const sibling of wrap.querySelectorAll(".seg-btn")) {
        sibling.classList.remove("is-active");
        sibling.setAttribute("aria-pressed", "false");
      }
      btn.classList.add("is-active");
      btn.setAttribute("aria-pressed", "true");
      schedulePreview(true);
    });
    wrap.append(btn);
  });
  return wrap;
}

function buildExtraVarsSection() {
  const section = el("div", "extra-vars-section");

  const activeCount = state.form.extraVars.filter((r) => r.key.trim() !== "").length;
  const trigger = el("button", "disclosure-trigger");
  trigger.type = "button";
  trigger.setAttribute("aria-expanded", String(state.extraVarsOpen));
  const badge = el("span", "badge count-num", String(activeCount));
  badge.id = "extra-vars-count";
  trigger.append(el("span", "disclosure-chevron", "›"), el("span", "", "Extra Vars"), badge);

  const body = el("div", `collapsible${state.extraVarsOpen ? " is-open" : ""}`);
  const inner = el("div", "collapsible-inner");
  const list = el("div", "extra-vars-list");
  list.id = "extra-vars-list";

  const renderRows = () => {
    list.replaceChildren();
    const validCount = state.form.extraVars.filter((r) => r.key.trim() !== "").length;
    badge.textContent = String(validCount);

    state.form.extraVars.forEach((row, idx) => {
      const rowWrap = el("div", "extra-var-row");
      const keyInput = el("input", "text-input mono");
      keyInput.type = "text";
      keyInput.placeholder = "key";
      keyInput.value = row.key;
      keyInput.spellcheck = false;
      keyInput.addEventListener("input", () => {
        row.key = keyInput.value;
        badge.textContent = String(state.form.extraVars.filter((r) => r.key.trim() !== "").length);
        schedulePreview(false);
      });

      const valInput = el("input", "text-input mono");
      valInput.type = "text";
      valInput.placeholder = "value";
      valInput.value = row.value;
      valInput.spellcheck = false;
      const updateValStyle = () => {
        valInput.classList.toggle("is-invalid", row.value.trim().startsWith("@"));
      };
      updateValStyle();
      valInput.addEventListener("input", () => {
        row.value = valInput.value;
        updateValStyle();
        schedulePreview(false);
      });

      const delBtn = el("button", "icon-btn mono", "×");
      delBtn.type = "button";
      delBtn.title = "Remove variable";
      delBtn.addEventListener("click", () => {
        state.form.extraVars.splice(idx, 1);
        renderRows();
        schedulePreview(true);
      });

      rowWrap.append(keyInput, valInput, delBtn);
      list.append(rowWrap);
    });

    const addBtn = el("button", "btn-ghost", "+ Add variable");
    addBtn.type = "button";
    addBtn.addEventListener("click", () => {
      state.form.extraVars.push({ key: "", value: "" });
      renderRows();
      const inputs = list.querySelectorAll("input");
      if (inputs.length >= 2) inputs[inputs.length - 2].focus();
    });
    list.append(addBtn);
  };

  trigger.addEventListener("click", () => {
    state.extraVarsOpen = !state.extraVarsOpen;
    trigger.setAttribute("aria-expanded", String(state.extraVarsOpen));
    body.classList.toggle("is-open", state.extraVarsOpen);
    if (state.extraVarsOpen && state.form.extraVars.length === 0) {
      state.form.extraVars.push({ key: "", value: "" });
      renderRows();
    }
  });

  renderRows();
  inner.append(list);
  body.append(inner);
  section.append(trigger, body);
  return section;
}

function renderJustBuilder() {
  const recipe = findJustRecipe(state.form.recipe);
  const header = el("div", "target-header");
  const titleRow = el("div", "target-title-row");
  titleRow.append(
    el("h1", "target-title mono", `just ${state.form.recipe}`),
    el("span", "badge badge-accent mono", "just"),
  );
  if (state.form.presetName) {
    titleRow.append(el("span", "badge badge-accent", `preset: ${state.form.presetName}`));
  }
  if (recipe?.private) {
    titleRow.append(el("span", "badge mono", "private"));
  }
  if (state.form.dangerous) {
    titleRow.append(el("span", "badge badge-danger", "dangerous"));
  }

  const headerActions = buildTargetHeaderActions(() => {
    if (state.selected?.type === "preset") applyPresetSelection(state.selected.id);
    else applyJustSelection(state.form.recipe);
    renderLaunchBuilder();
  });

  header.append(titleRow, headerActions);
  els.launchBuilder.append(header);

  const desc = recipe?.doc || findPreset(state.form.presetId)?.description;
  if (desc) {
    els.launchBuilder.append(el("p", "target-desc", desc));
  }

  const sections = el("div", "form-sections");

  const paramList = el("div", "param-list");
  if (recipe?.parameters?.length) {
    for (const p of recipe.parameters) {
      const row = el("div", "param-row");
      const label = el("label", "mono muted", p.default ? `${p.name} (default: ${p.default})` : p.name);
      const input = el("input", "text-input mono");
      input.type = "text";
      input.value = state.form.justParamValues[p.name] ?? "";
      input.placeholder = p.default || p.name;
      input.spellcheck = false;
      input.addEventListener("input", () => {
        state.form.justParamValues[p.name] = input.value;
        schedulePreview(false);
      });
      row.append(label, input);
      paramList.append(row);
    }
  } else {
    paramList.append(el("span", "muted", "No declared parameters"));
  }
  sections.append(formRow("Parameters", paramList));

  const extraInput = el("input", "text-input mono");
  extraInput.type = "text";
  extraInput.placeholder = "Optional additional arguments (space-separated)";
  extraInput.value = state.form.justExtraArgs;
  extraInput.spellcheck = false;
  extraInput.addEventListener("input", () => {
    state.form.justExtraArgs = extraInput.value;
    schedulePreview(false);
  });
  sections.append(formRow("Extra args", extraInput));

  els.launchBuilder.append(sections);
}

function formRow(labelText, controlNode) {
  const row = el("div", "form-row");
  row.append(el("div", "form-label", labelText), controlNode);
  return row;
}

function buildTargetHeaderActions(onReset) {
  const wrap = el("div", "target-header-actions");
  const activePreset = state.form.presetId ? findPreset(state.form.presetId) : null;

  if (activePreset) {
    const expBtn = el("button", "btn-ghost", "Export YAML");
    expBtn.type = "button";
    expBtn.addEventListener("click", () => exportPresetByID(activePreset.id));
    wrap.append(expBtn);

    if (activePreset.source === "local") {
      const delBtn = el("button", "btn-ghost", "Delete");
      delBtn.type = "button";
      delBtn.addEventListener("click", () => deleteLocalPreset(activePreset));
      wrap.append(delBtn);
    }
  }

  const resetBtn = el("button", "btn-ghost", "Reset");
  resetBtn.type = "button";
  resetBtn.addEventListener("click", onReset);
  wrap.append(resetBtn);
  return wrap;
}

function renderInventoryAndMeta() {
  const snap = state.snapshot;
  if (!snap) return;

  const inv = snap.inventory || { available: false, groups: [], hosts: [] };
  els.inventorySummary.textContent = inv.available
    ? `${inv.groups.length} groups · ${inv.hosts.length} hosts`
    : "unavailable";

  els.repoMeta.replaceChildren();
  const cfg = snap.repo?.ansible_cfg || {};
  const items = [
    ["dir", snap.repo?.dir],
    ["ansible.cfg", cfg.found ? cfg.inventory || "found" : "none"],
    ["remote_user", cfg.remote_user || "—"],
    ["default_limit", snap.config?.default_limit || "—"],
    ["justfile", snap.repo?.justfile || "none"],
  ];
  for (const [k, v] of items) {
    const span = el("span", "");
    span.append(el("span", "muted", `${k}: `), el("span", "mono", v || "—"));
    els.repoMeta.append(span);
  }

  els.inventoryGrid.replaceChildren();
  if (!inv.available) {
    els.inventoryGrid.append(
      el("p", "muted", "Live inventory could not be loaded. Check diagnostics above."),
    );
    return;
  }

  const groupsCol = el("div");
  groupsCol.append(el("h3", "inv-col-title", "Groups (click to toggle --limit)"));
  const gTable = el("table", "inv-table");
  for (const g of inv.groups) {
    const tr = document.createElement("tr");
    const tdName = document.createElement("td");
    const gBtn = el("button", `inv-host-btn mono${isTokenInLimit(g.name) ? " is-active" : ""}`, g.name);
    gBtn.type = "button";
    gBtn.addEventListener("click", () => {
      if (state.form.kind === "playbook") toggleLimitToken(g.name);
    });
    tdName.append(gBtn);
    const members = [...(g.hosts || []), ...(g.children || []).map((c) => `@${c}`)];
    tr.append(tdName, el("td", "mono muted", members.length ? members.join(", ") : "—"));
    gTable.append(tr);
  }
  groupsCol.append(gTable);

  const hostsCol = el("div");
  hostsCol.append(el("h3", "inv-col-title", "Hosts (click to toggle --limit)"));
  const hTable = el("table", "inv-table");
  for (const h of inv.hosts) {
    const tr = document.createElement("tr");
    const tdHost = document.createElement("td");
    const hBtn = el("button", `inv-host-btn mono${isTokenInLimit(h.name) ? " is-active" : ""}`, h.name);
    hBtn.type = "button";
    hBtn.addEventListener("click", () => {
      if (state.form.kind === "playbook") toggleLimitToken(h.name);
    });
    tdHost.append(hBtn);

    const details = [
      h.ansible_host,
      h.ansible_port ? `:${h.ansible_port}` : "",
      h.ansible_connection ? ` (${h.ansible_connection})` : "",
    ]
      .join("")
      .trim();
    tr.append(tdHost, el("td", "mono muted", details || "—"));
    hTable.append(tr);
  }
  hostsCol.append(hTable);

  els.inventoryGrid.append(groupsCol, hostsCol);
}

function renderPreviewBar() {
  if (!state.selected) {
    els.previewBar.hidden = true;
    return;
  }
  els.previewBar.hidden = false;

  const hasError = Boolean(state.previewError);
  const warnings = state.preview?.warnings || [];
  const noticeText = hasError ? state.previewError : warnings[0] || "";

  els.previewNotice.textContent = noticeText;
  els.previewNotice.classList.toggle("is-error", hasError);
  els.previewNoticeWrap.classList.toggle("is-open", Boolean(noticeText));

  els.previewCmd.textContent = state.preview?.command || (hasError ? "Invalid parameters" : "…");
  const isRunning = state.run.current?.status === "running";
  els.btnCopy.disabled = !state.preview?.command;
  els.btnSavePreset.disabled = !state.preview?.command;
  els.btnRun.disabled = !state.preview?.command || isRunning;

  const isDangerRun = Boolean(state.preview?.requires_confirmation);
  els.btnRun.classList.toggle("btn-danger", isDangerRun);
  els.btnRun.classList.toggle("btn-primary", !isDangerRun);
}

function renderError(message) {
  els.launchBuilder.replaceChildren();
  const box = el("div", "empty-state");
  box.append(el("p", "empty-title", "Unable to load repository"), el("p", "empty-sub", message));
  els.launchBuilder.append(box);
  els.previewBar.hidden = true;
}

/* Actions: Copy & Run */

async function copyPreviewCommand() {
  const cmd = state.preview?.command;
  if (!cmd) return;
  try {
    await navigator.clipboard.writeText(cmd);
    els.btnCopy.textContent = "Copied";
    showToast("Command copied to clipboard");
    setTimeout(() => {
      els.btnCopy.textContent = "Copy";
    }, 1400);
  } catch {
    showToast("Clipboard unavailable — select and copy the command manually");
  }
}

async function triggerRunFlow() {
  if (!state.selected) return;
  await fetchPreview();
  if (!state.preview || state.previewError) {
    showToast(state.previewError || "Fix validation errors before running");
    return;
  }
  if (state.preview.requires_confirmation) {
    openDangerConfirm(state.preview.command, () => executeValidatedRun(true, null));
    return;
  }
  executeValidatedRun(false);
}

function openDangerConfirm(commandText, onConfirm) {
  state.pendingConfirmAction = onConfirm;
  els.confirmModalCmd.textContent = commandText;
  openModal(els.confirmModal, true, els.confirmCancel);
}

function closeDangerConfirm() {
  state.pendingConfirmAction = null;
  openModal(els.confirmModal, false);
}

async function executeValidatedRun(confirmedDangerous, overrideRequest = null) {
  openModal(els.confirmModal, false);
  const payload = overrideRequest
    ? { ...overrideRequest, confirm_dangerous: Boolean(confirmedDangerous) }
    : { ...buildRunRequestPayload(), confirm_dangerous: Boolean(confirmedDangerous) };

  try {
    const res = await fetch("/api/runs", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
      },
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (!res.ok) {
      showToast(data.error || `Run failed to start (HTTP ${res.status})`);
      return;
    }
    attachToRun(data.run, true);
  } catch (err) {
    showToast(`Failed to start run: ${err.message}`);
  }
}

/* Live Runner & SSE Stream */

const ALLOWED_ANSI_CLS = /^(ansi-(fg|bg)-([0-9]|1[0-5])|ansi-(bold|dim|italic|underline))$/;

function sanitizeAnsiClass(raw) {
  if (!raw) return "";
  return raw
    .split(/\s+/)
    .filter((tok) => ALLOWED_ANSI_CLS.test(tok))
    .join(" ");
}

function formatDuration(ms) {
  const safeMs = Math.max(0, Number(ms) || 0);
  if (safeMs < 60_000) {
    return `${(safeMs / 1000).toFixed(1)}s`;
  }
  const totalSec = Math.floor(safeMs / 1000);
  const min = Math.floor(totalSec / 60);
  const sec = (safeMs / 1000 - min * 60).toFixed(1).padStart(4, "0");
  return `${min}m ${sec}s`;
}

function closeRunStream() {
  clearTimeout(state.run.reconnectTimer);
  state.run.reconnectTimer = null;
  if (state.run.eventSource) {
    state.run.eventSource.close();
    state.run.eventSource = null;
  }
}

function stopDurationTicker() {
  clearInterval(state.run.timerInterval);
  state.run.timerInterval = null;
}

function startDurationTicker() {
  stopDurationTicker();
  const tick = () => {
    const cur = state.run.current;
    if (!cur) return;
    if (cur.status === "running") {
      const started = Date.parse(cur.started_at);
      const elapsed = Number.isFinite(started) ? Date.now() - started : cur.duration_ms || 0;
      els.outDuration.textContent = formatDuration(elapsed);
    } else {
      els.outDuration.textContent = formatDuration(cur.duration_ms || 0);
      stopDurationTicker();
    }
  };
  tick();
  if (state.run.current?.status === "running") {
    state.run.timerInterval = setInterval(tick, 100);
  }
}

function attachToRun(runSummary, switchToOutput = true) {
  closeRunStream();
  stopDurationTicker();

  state.run.current = runSummary;
  state.run.lastSeq = 0;
  state.run.stopSent = false;
  state.run.autoScroll = true;
  state.run.renderedSeqs = new Set();

  els.logLines.replaceChildren();
  els.btnJumpBottom.hidden = true;

  renderOutputHeader();
  renderRecap(runSummary.recap || null);
  renderGlobalRunStatus();
  renderPreviewBar();
  if (state.historyLoaded) {
    renderHistory();
  }
  startDurationTicker();

  if (switchToOutput) {
    setActiveTab("output");
  }

  connectRunStream(runSummary.id, 0);
}

function connectRunStream(runId, afterSeq = 0) {
  closeRunStream();
  const qs = afterSeq > 0 ? `?after=${encodeURIComponent(String(afterSeq))}` : "";
  const es = new EventSource(`/api/runs/${encodeURIComponent(runId)}/events${qs}`);
  state.run.eventSource = es;

  es.addEventListener("line", (ev) => {
    try {
      const line = JSON.parse(ev.data);
      appendLogLine(line);
    } catch {
      // Ignore malformed chunk.
    }
  });

  es.addEventListener("recap", (ev) => {
    try {
      const recap = JSON.parse(ev.data);
      if (state.run.current && state.run.current.id === runId) {
        state.run.current.recap = recap;
        renderRecap(recap);
      }
    } catch {
      // Ignore malformed recap.
    }
  });

  es.addEventListener("status", (ev) => {
    try {
      const st = JSON.parse(ev.data);
      if (state.run.current && state.run.current.id === runId) {
        state.run.current.status = st.status;
        state.run.current.exit_code = st.exit_code;
        state.run.current.duration_ms = st.duration_ms;
        state.run.current.finished_at = st.finished_at;
        if (st.recap) {
          state.run.current.recap = st.recap;
          renderRecap(st.recap);
        }
        renderOutputHeader();
        renderGlobalRunStatus();
        renderPreviewBar();
        stopDurationTicker();
        fetchHistory();
      }
    } finally {
      closeRunStream();
    }
  });

  es.onerror = () => {
    const cur = state.run.current;
    if (!cur || cur.id !== runId || cur.status !== "running") {
      closeRunStream();
      return;
    }
    closeRunStream();
    state.run.reconnectTimer = setTimeout(() => {
      if (state.run.current?.id === runId && state.run.current?.status === "running") {
        connectRunStream(runId, state.run.lastSeq);
      }
    }, 1000);
  };
}

function appendLogLine(line) {
  if (!line || typeof line.seq !== "number") return;
  if (state.run.renderedSeqs.has(line.seq)) return;
  state.run.renderedSeqs.add(line.seq);
  if (line.seq > state.run.lastSeq) state.run.lastSeq = line.seq;

  const row = el("div", "log-line");
  const seqNode = el("span", "log-seq", String(line.seq));
  const content = el("span", "log-content");

  const spans = Array.isArray(line.spans) ? line.spans : [];
  if (spans.length === 0) {
    content.textContent = " ";
  } else {
    for (const sp of spans) {
      const span = document.createElement("span");
      const safeCls = sanitizeAnsiClass(sp.cls);
      if (safeCls) span.className = safeCls;
      span.textContent = sp.text || "";
      content.append(span);
    }
  }

  row.append(seqNode, content);
  els.logLines.append(row);

  if (state.run.autoScroll) {
    els.logScroll.scrollTop = els.logScroll.scrollHeight;
  }
}

function renderGlobalRunStatus() {
  const cur = state.run.current;
  const running = cur?.status === "running";
  els.runStatusPill.classList.toggle("is-running", running);
  els.runStatusPill.classList.toggle("is-idle", !running);
  els.runStatusPill.title = running ? "Open live output" : "No active run";
  els.runStatusText.textContent = running ? `running · ${cur.target}` : "idle";
  els.outputTabDot.hidden = !running;
  requestAnimationFrame(positionTabIndicator);
}

function renderOutputHeader() {
  const cur = state.run.current;
  if (!cur) {
    els.outputEmpty.hidden = false;
    els.outputView.hidden = true;
    return;
  }
  els.outputEmpty.hidden = true;
  els.outputView.hidden = false;

  const st = cur.status || "running";
  const badgeClass =
    st === "succeeded"
      ? "badge badge-ok mono"
      : st === "failed"
        ? "badge badge-danger mono"
        : st === "stopped"
          ? "badge badge-warn mono"
          : "badge badge-accent mono";

  els.outStatusBadge.className = badgeClass;
  els.outStatusBadge.textContent = st;
  els.outTarget.textContent = cur.target || cur.kind;
  els.outCommand.textContent = cur.command || "";
  els.outDuration.textContent = formatDuration(cur.duration_ms || 0);

  if (typeof cur.exit_code === "number" && st !== "running") {
    els.outExitBadge.hidden = false;
    els.outExitBadge.textContent = `exit ${cur.exit_code}`;
  } else {
    els.outExitBadge.hidden = true;
  }

  const running = st === "running";
  els.btnStop.hidden = !running;
  els.btnStop.textContent = state.run.stopSent ? "Force Kill" : "Stop";
  els.btnRerunOutput.hidden = running;
}

function renderRecap(recap) {
  if (!recap || !recap.hosts?.length) {
    els.recapWrap.classList.remove("is-open");
    els.recapPills.replaceChildren();
    els.recapHosts.replaceChildren();
    return;
  }

  const t = recap.totals || {};
  els.recapPills.replaceChildren();
  const pillSpecs = [
    ["ok", t.ok || 0, "badge-ok", true],
    ["changed", t.changed || 0, t.changed > 0 ? "badge-warn" : "", true],
    ["unreachable", t.unreachable || 0, t.unreachable > 0 ? "badge-danger" : "", t.unreachable > 0],
    ["failed", t.failed || 0, t.failed > 0 ? "badge-danger" : "", true],
    ["skipped", t.skipped || 0, "", t.skipped > 0],
    ["rescued", t.rescued || 0, "badge-accent", t.rescued > 0],
    ["ignored", t.ignored || 0, "", t.ignored > 0],
  ];

  els.recapPills.append(el("span", "muted mono", "PLAY RECAP"));
  for (const [label, count, cls, alwaysShow] of pillSpecs) {
    if (!alwaysShow && count === 0) continue;
    els.recapPills.append(el("span", `badge ${cls} mono count-num`.trim(), `${label}=${count}`));
  }

  els.recapHosts.replaceChildren();
  for (const h of recap.hosts) {
    const item = el("span", "recap-host-item mono");
    const hostColor =
      h.failed > 0 || h.unreachable > 0
        ? "ansi-fg-1"
        : h.changed > 0
          ? "ansi-fg-3"
          : "ansi-fg-2";
    item.append(
      el("span", hostColor, h.host),
      el("span", "muted count-num", `ok=${h.ok} chg=${h.changed} fail=${h.failed}`),
    );
    els.recapHosts.append(item);
  }

  els.recapWrap.classList.add("is-open");
}

async function stopActiveRun() {
  const cur = state.run.current;
  if (!cur || cur.status !== "running") return;
  const force = state.run.stopSent;
  try {
    const res = await fetch(
      `/api/runs/${encodeURIComponent(cur.id)}/stop${force ? "?force=true" : ""}`,
      { method: "POST", headers: { Accept: "application/json" } },
    );
    const data = await res.json();
    if (!res.ok) {
      showToast(data.error || `Stop failed (HTTP ${res.status})`);
      return;
    }
    state.run.stopSent = true;
    renderOutputHeader();
    showToast(`Sent ${data.signal || (force ? "SIGKILL" : "SIGINT")} to process group`);
  } catch (err) {
    showToast(`Failed to stop run: ${err.message}`);
  }
}

async function rerunCurrentOutput() {
  const cur = state.run.current;
  if (!cur || !cur.request) return;
  if (cur.dangerous && !cur.request.check) {
    openDangerConfirm(cur.command, () => executeValidatedRun(true, cur.request));
    return;
  }
  await executeValidatedRun(false, cur.request);
}

/* Presets (Save / Delete / Export YAML) */

function buildPresetPayloadFromForm(name, description, dangerous, existingID = "") {
  const req = buildRunRequestPayload();
  return {
    id: existingID || undefined,
    name: name.trim(),
    description: description.trim() || undefined,
    kind: req.kind,
    playbook: req.playbook,
    limit: req.limit,
    tags: req.tags,
    skip_tags: req.skip_tags,
    check: Boolean(req.check),
    diff: Boolean(req.diff),
    verbosity: Number(req.verbosity || 0),
    extra_vars: req.extra_vars,
    recipe: req.recipe,
    just_args: req.just_args,
    dangerous: Boolean(dangerous),
  };
}

function openSavePresetModal() {
  const activePreset = state.form.presetId ? findPreset(state.form.presetId) : null;
  const editingLocal = activePreset?.source === "local";
  els.savePresetTitle.textContent = editingLocal ? "Update Local Preset" : "Save Local Preset";
  els.savePresetSubmit.textContent = editingLocal ? "Update Preset" : "Save Preset";
  els.savePresetForm.dataset.editingId = editingLocal ? activePreset.id : "";

  els.presetNameInput.value = editingLocal ? activePreset.name : state.form.presetName || "";
  els.presetDescInput.value = editingLocal ? activePreset.description || "" : "";
  els.presetDangerInput.checked = Boolean(state.form.dangerous || state.preview?.dangerous);
  els.savePresetError.hidden = true;
  els.savePresetError.textContent = "";

  openModal(els.savePresetModal, true, els.presetNameInput);
}

async function submitSavePreset(ev) {
  ev.preventDefault();
  const editingId = els.savePresetForm.dataset.editingId || "";
  const payload = buildPresetPayloadFromForm(
    els.presetNameInput.value,
    els.presetDescInput.value,
    els.presetDangerInput.checked,
    editingId,
  );

  els.savePresetError.hidden = true;
  try {
    const res = await fetch("/api/presets", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
      },
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (!res.ok) {
      els.savePresetError.textContent = data.error || `Failed to save preset (HTTP ${res.status})`;
      els.savePresetError.hidden = false;
      return;
    }

    await refreshPresetsOnly();
    openModal(els.savePresetModal, false);
    selectItem("preset", data.preset.id);
    showToast(editingId ? `Updated preset "${data.preset.name}"` : `Saved preset "${data.preset.name}"`);
  } catch (err) {
    els.savePresetError.textContent = err.message;
    els.savePresetError.hidden = false;
  }
}

async function deleteLocalPreset(preset) {
  if (!preset || preset.source !== "local") return;
  try {
    const res = await fetch(`/api/presets/${encodeURIComponent(preset.id)}`, {
      method: "DELETE",
      headers: { Accept: "application/json" },
    });
    const data = await res.json();
    if (!res.ok) {
      showToast(data.error || `Failed to delete preset (HTTP ${res.status})`);
      return;
    }
    await refreshPresetsOnly();
    if (state.selected?.type === "preset" && state.selected.id === preset.id) {
      state.selected = null;
      ensureDefaultSelection();
    }
    renderAll();
    showToast(`Deleted preset "${preset.name}"`);
  } catch (err) {
    showToast(`Delete failed: ${err.message}`);
  }
}

async function refreshPresetsOnly() {
  const res = await fetch("/api/presets", { headers: { Accept: "application/json" } });
  if (!res.ok || !state.snapshot) return;
  const data = await res.json();
  state.snapshot.presets = {
    project: data.project || [],
    local: data.local || [],
  };
  renderSidebar();
}

async function exportPresetByID(presetId) {
  try {
    const res = await fetch(`/api/presets/${encodeURIComponent(presetId)}/export`, {
      headers: { Accept: "application/json" },
    });
    const data = await res.json();
    if (!res.ok) {
      showToast(data.error || `Export failed (HTTP ${res.status})`);
      return;
    }
    showExportModal(data.yaml);
  } catch (err) {
    showToast(`Export failed: ${err.message}`);
  }
}

async function exportPresetPayload(payload) {
  try {
    const res = await fetch("/api/presets/export", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
      },
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (!res.ok) {
      showToast(data.error || `Export failed (HTTP ${res.status})`);
      return;
    }
    showExportModal(data.yaml);
  } catch (err) {
    showToast(`Export failed: ${err.message}`);
  }
}

function showExportModal(yamlText) {
  els.exportYamlPre.textContent = yamlText;
  openModal(els.exportModal, true, els.btnCopyYaml);
}

/* History Tab */

async function fetchHistory() {
  try {
    const res = await fetch("/api/history?limit=50", { headers: { Accept: "application/json" } });
    if (!res.ok) return;
    const data = await res.json();
    state.history = data.runs || [];
    state.historyLoaded = true;
    renderHistory();
  } catch {
    // Keep previous history state on transient failure.
  }
}

function renderHistory() {
  const runs = state.history || [];
  els.historyCount.textContent = String(runs.length);
  els.historyContainer.replaceChildren();

  if (runs.length === 0) {
    const empty = el("div", "empty-state");
    empty.append(
      el("p", "empty-title", "Run history is empty"),
      el("p", "empty-sub", "Completed runs are stored locally in XDG data dir without raw log output."),
    );
    els.historyContainer.append(empty);
    return;
  }

  const list = el("div", "history-list");
  for (const run of runs) {
    list.append(buildHistoryRow(run));
  }
  els.historyContainer.append(list);
}

function buildHistoryRow(run) {
  const row = el("article", "history-row");

  const summary = el("div", "history-summary");
  const main = el("div", "history-main");

  const expandBtn = el("button", "history-expand-btn", "›");
  expandBtn.type = "button";
  expandBtn.setAttribute("aria-expanded", "false");
  expandBtn.setAttribute("aria-label", `Toggle details for ${run.target}`);

  const stClass =
    run.status === "succeeded"
      ? "badge badge-ok mono"
      : run.status === "failed"
        ? "badge badge-danger mono"
        : "badge badge-warn mono";
  main.append(expandBtn, el("span", stClass, run.status), el("span", "history-target mono", run.target));

  if (run.request?.limit) {
    main.append(el("span", "badge mono", run.request.limit));
  }
  if (run.request?.check) {
    main.append(el("span", "badge mono", "--check"));
  }
  if (run.recap?.totals) {
    const t = run.recap.totals;
    const recapText = `ok=${t.ok} chg=${t.changed}${t.failed > 0 ? ` fail=${t.failed}` : ""}`;
    main.append(
      el(
        "span",
        `badge ${t.failed > 0 || t.unreachable > 0 ? "badge-danger" : t.changed > 0 ? "badge-warn" : "badge-ok"} mono count-num`,
        recapText,
      ),
    );
  }

  const meta = el("div", "history-meta");
  meta.append(
    el("span", "mono count-num", formatTimestamp(run.started_at)),
    el("span", "mono count-num", formatDuration(run.duration_ms || 0)),
  );

  const actions = el("div", "history-actions");

  const rerunBtn = el("button", "btn-ghost", "Re-run");
  rerunBtn.type = "button";
  rerunBtn.disabled = state.run.current?.status === "running";
  rerunBtn.addEventListener("click", () => {
    if (run.dangerous && !run.request?.check) {
      openDangerConfirm(run.command, () => executeValidatedRun(true, run.request));
      return;
    }
    executeValidatedRun(false, run.request);
  });

  const loadBtn = el("button", "btn-ghost", "Load");
  loadBtn.type = "button";
  loadBtn.title = "Load parameters into Launch form";
  loadBtn.addEventListener("click", () => loadRunIntoForm(run));

  actions.append(rerunBtn, loadBtn);

  if (run.has_live_log) {
    const outBtn = el("button", "btn-ghost", "View output");
    outBtn.type = "button";
    outBtn.addEventListener("click", () => openBufferedRunOutput(run.id));
    actions.append(outBtn);
  }

  summary.append(main, meta, actions);

  const drawer = el("div", "collapsible");
  const drawerInner = el("div", "collapsible-inner");
  const detail = el("div", "history-detail");

  const cmdBox = el("div", "history-detail-cmd");
  cmdBox.append(el("code", "mono", `$ ${run.command}`));
  const copyBtn = el("button", "btn-ghost", "Copy");
  copyBtn.type = "button";
  copyBtn.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(run.command);
      showToast("Command copied");
    } catch {
      showToast("Clipboard unavailable");
    }
  });
  cmdBox.append(copyBtn);
  detail.append(cmdBox);

  if (run.recap?.hosts?.length) {
    const hostsRow = el("div", "recap-hosts");
    for (const h of run.recap.hosts) {
      const item = el("span", "recap-host-item mono");
      item.append(
        el("span", "", h.host),
        el("span", "muted count-num", `ok=${h.ok} chg=${h.changed} fail=${h.failed} skip=${h.skipped}`),
      );
      hostsRow.append(item);
    }
    detail.append(hostsRow);
  }

  const footer = el("div", "history-detail-footer");
  const infoParts = [];
  if (typeof run.exit_code === "number") infoParts.push(`exit ${run.exit_code}`);
  if (run.request?.tags?.length) infoParts.push(`tags: ${run.request.tags.join(",")}`);
  if (run.request?.skip_tags?.length) infoParts.push(`skip: ${run.request.skip_tags.join(",")}`);
  footer.append(el("span", "muted mono", infoParts.join(" · ") || run.id));

  const expYamlBtn = el("button", "btn-ghost", "Export YAML");
  expYamlBtn.type = "button";
  expYamlBtn.addEventListener("click", () => {
    const req = run.request || {};
    exportPresetPayload({
      name: `${run.target} preset`,
      kind: req.kind || run.kind || "playbook",
      playbook: req.playbook || (run.kind === "playbook" ? run.target : undefined),
      limit: req.limit,
      tags: req.tags,
      skip_tags: req.skip_tags,
      check: Boolean(req.check),
      diff: Boolean(req.diff),
      verbosity: Number(req.verbosity || 0),
      extra_vars: req.extra_vars,
      recipe: req.recipe || (run.kind === "just" ? run.target : undefined),
      just_args: req.just_args,
      dangerous: Boolean(run.dangerous),
    });
  });
  footer.append(expYamlBtn);
  detail.append(footer);

  drawerInner.append(detail);
  drawer.append(drawerInner);

  expandBtn.addEventListener("click", () => {
    const open = expandBtn.getAttribute("aria-expanded") === "true";
    expandBtn.setAttribute("aria-expanded", String(!open));
    drawer.classList.toggle("is-open", !open);
  });

  row.append(summary, drawer);
  return row;
}

function loadRunIntoForm(run) {
  const req = run.request || {};
  const kind = req.kind || run.kind || "playbook";

  state.form = createEmptyForm();
  state.form.kind = kind;
  state.form.dangerous = Boolean(run.dangerous);

  if (kind === "just") {
    const recipeName = req.recipe || run.target;
    state.selected = { type: "just", id: recipeName };
    state.form.recipe = recipeName;
    const recipe = findJustRecipe(recipeName);
    const args = req.just_args || [];
    const paramValues = {};
    const extras = [];
    if (recipe?.parameters?.length) {
      recipe.parameters.forEach((p, idx) => {
        paramValues[p.name] = idx < args.length ? args[idx] : p.default || "";
      });
      if (args.length > recipe.parameters.length) extras.push(...args.slice(recipe.parameters.length));
    } else {
      extras.push(...args);
    }
    state.form.justParamValues = paramValues;
    state.form.justExtraArgs = extras.join(" ");
  } else {
    const pbPath = req.playbook || run.target;
    state.selected = { type: "playbook", id: pbPath };
    state.form.playbook = pbPath;
    state.form.limit = req.limit || "";
    state.form.tags = [...(req.tags || [])];
    state.form.skipTags = [...(req.skip_tags || [])];
    state.form.check = Boolean(req.check);
    state.form.diff = Boolean(req.diff);
    state.form.verbosity = Number(req.verbosity || 0);
    state.form.extraVars = Object.entries(req.extra_vars || {}).map(([key, value]) => ({
      key,
      value: String(value),
    }));
    state.extraVarsOpen = state.form.extraVars.length > 0;
    loadPlaybookTags(pbPath);
  }

  setActiveTab("launch");
  renderSidebar();
  renderLaunchBuilder();
  renderInventoryAndMeta();
  schedulePreview(true);
  showToast(`Loaded "${run.target}" into Launch form`);
}

async function openBufferedRunOutput(runId) {
  try {
    const res = await fetch(`/api/runs/${encodeURIComponent(runId)}`, {
      headers: { Accept: "application/json" },
    });
    const data = await res.json();
    if (!res.ok) {
      showToast(data.error || "Live log buffer expired for this run");
      return;
    }
    if (data.run?.status === "running") {
      attachToRun(data.run, true);
      return;
    }

    closeRunStream();
    stopDurationTicker();
    state.run.current = data.run;
    state.run.lastSeq = 0;
    state.run.stopSent = false;
    state.run.autoScroll = false;
    state.run.renderedSeqs = new Set();
    els.logLines.replaceChildren();
    els.btnJumpBottom.hidden = true;

    renderOutputHeader();
    renderRecap(data.run.recap || null);
    renderGlobalRunStatus();
    renderPreviewBar();

    for (const line of data.lines || []) {
      appendLogLine(line);
    }
    els.logScroll.scrollTop = els.logScroll.scrollHeight;
    setActiveTab("output");
  } catch (err) {
    showToast(`Failed to open output: ${err.message}`);
  }
}

function formatTimestamp(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso || "";
  const pad = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

async function checkActiveRunOnLoad() {
  try {
    const res = await fetch("/api/runs/active", { headers: { Accept: "application/json" } });
    if (!res.ok) return;
    const data = await res.json();
    if (data?.run) {
      attachToRun(data.run, false);
    }
  } catch {
    // Non-fatal on initial load.
  }
}

/* Utilities */

function matchesQuery(q, ...fields) {
  if (!q) return true;
  return fields.some((f) => typeof f === "string" && f.toLowerCase().includes(q));
}

function toggleArrayItem(arr, value) {
  const idx = arr.indexOf(value);
  if (idx >= 0) arr.splice(idx, 1);
  else arr.push(value);
}

function removeArrayItem(arr, value) {
  const idx = arr.indexOf(value);
  if (idx >= 0) arr.splice(idx, 1);
}

/* Events */

function bindEvents() {
  els.btnTheme.addEventListener("click", toggleTheme);
  els.btnRefresh.addEventListener("click", () => fetchDiscovery(true));
  els.runStatusPill.addEventListener("click", () => {
    if (state.run.current) setActiveTab("output");
  });
  els.btnKeys.addEventListener("click", () => openModal(els.keysModal, true, els.keysModalClose));
  els.keysModalClose.addEventListener("click", () => openModal(els.keysModal, false));
  els.keysModal.addEventListener("click", (ev) => {
    if (ev.target === els.keysModal) openModal(els.keysModal, false);
  });

  els.confirmModalClose.addEventListener("click", closeDangerConfirm);
  els.confirmCancel.addEventListener("click", closeDangerConfirm);
  els.confirmProceed.addEventListener("click", () => {
    const fn = state.pendingConfirmAction;
    closeDangerConfirm();
    if (fn) fn();
  });
  els.confirmModal.addEventListener("click", (ev) => {
    if (ev.target === els.confirmModal) closeDangerConfirm();
  });

  els.btnSavePreset.addEventListener("click", openSavePresetModal);
  els.savePresetClose.addEventListener("click", () => openModal(els.savePresetModal, false));
  els.savePresetCancel.addEventListener("click", () => openModal(els.savePresetModal, false));
  els.savePresetModal.addEventListener("click", (ev) => {
    if (ev.target === els.savePresetModal) openModal(els.savePresetModal, false);
  });
  els.savePresetForm.addEventListener("submit", submitSavePreset);
  els.btnExportFromModal.addEventListener("click", () => {
    const name = els.presetNameInput.value.trim() || state.form.presetName || "Custom preset";
    const payload = buildPresetPayloadFromForm(
      name,
      els.presetDescInput.value,
      els.presetDangerInput.checked,
    );
    openModal(els.savePresetModal, false);
    exportPresetPayload(payload);
  });

  els.exportModalClose.addEventListener("click", () => openModal(els.exportModal, false));
  els.exportModalDone.addEventListener("click", () => openModal(els.exportModal, false));
  els.exportModal.addEventListener("click", (ev) => {
    if (ev.target === els.exportModal) openModal(els.exportModal, false);
  });
  els.btnCopyYaml.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(els.exportYamlPre.textContent || "");
      showToast("YAML copied to clipboard");
    } catch {
      showToast("Clipboard unavailable");
    }
  });

  els.btnHistoryRefresh.addEventListener("click", fetchHistory);

  els.btnCopy.addEventListener("click", copyPreviewCommand);
  els.btnRun.addEventListener("click", triggerRunFlow);
  els.btnStop.addEventListener("click", stopActiveRun);
  els.btnRerunOutput.addEventListener("click", rerunCurrentOutput);

  els.logScroll.addEventListener("scroll", () => {
    const gap = els.logScroll.scrollHeight - els.logScroll.scrollTop - els.logScroll.clientHeight;
    const nearBottom = gap < 36;
    state.run.autoScroll = nearBottom;
    els.btnJumpBottom.hidden = nearBottom;
  });

  els.btnJumpBottom.addEventListener("click", () => {
    state.run.autoScroll = true;
    els.logScroll.scrollTop = els.logScroll.scrollHeight;
    els.btnJumpBottom.hidden = true;
  });

  els.sidebarToggle.addEventListener("click", () => {
    const open = els.sidebar.classList.toggle("is-open");
    els.sidebarToggle.setAttribute("aria-expanded", String(open));
  });

  els.search.addEventListener("input", () => {
    state.search = els.search.value;
    renderSidebar();
  });

  for (const btn of els.tabButtons) {
    btn.addEventListener("click", () => setActiveTab(btn.dataset.tab));
  }

  bindDisclosure(els.diagnosticsToggle, els.diagnosticsBody);
  bindDisclosure(els.inventoryToggle, els.inventoryBody);

  window.addEventListener("resize", positionTabIndicator);

  document.addEventListener("keydown", (ev) => {
    const tag = document.activeElement?.tagName;
    const isInput = tag === "INPUT" || tag === "TEXTAREA" || document.activeElement?.isContentEditable;

    if ((ev.metaKey || ev.ctrlKey) && ev.key === "Enter") {
      if (!els.confirmModal.hidden) {
        ev.preventDefault();
        els.confirmProceed.click();
        return;
      }
      if (state.activeTab === "launch" && state.selected && state.run.current?.status !== "running") {
        ev.preventDefault();
        triggerRunFlow();
      }
      return;
    }

    if (ev.key === "Escape") {
      if (!els.savePresetModal.hidden) {
        ev.preventDefault();
        openModal(els.savePresetModal, false);
        return;
      }
      if (!els.exportModal.hidden) {
        ev.preventDefault();
        openModal(els.exportModal, false);
        return;
      }
      if (!els.confirmModal.hidden) {
        ev.preventDefault();
        closeDangerConfirm();
        return;
      }
      if (!els.keysModal.hidden) {
        ev.preventDefault();
        openModal(els.keysModal, false);
        return;
      }
      if (els.sidebar.classList.contains("is-open")) {
        ev.preventDefault();
        els.sidebar.classList.remove("is-open");
        els.sidebarToggle.setAttribute("aria-expanded", "false");
        return;
      }
      if (state.search) {
        state.search = "";
        els.search.value = "";
        renderSidebar();
        els.search.blur();
      }
      return;
    }

    if (ev.key === "/" && !isInput && !ev.metaKey && !ev.ctrlKey && !ev.altKey) {
      ev.preventDefault();
      els.search.focus();
      els.search.select();
      return;
    }

    if (ev.key === "?" && !isInput && !ev.metaKey && !ev.ctrlKey && !ev.altKey) {
      ev.preventDefault();
      openModal(els.keysModal, els.keysModal.hidden, els.keysModalClose);
    }
  });
}

initTheme();
bindEvents();
requestAnimationFrame(positionTabIndicator);
fetchDiscovery(false);
checkActiveRunOnLoad();
