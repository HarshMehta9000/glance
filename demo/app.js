const state = { data: null, filter: "all", sample: "" };
const $ = (selector) => document.querySelector(selector);
const $$ = (selector) => [...document.querySelectorAll(selector)];
const diffEl = $("[data-diff]");
const inputEl = $("[data-input]");
const gateEl = $("[data-gate]");
const terminalEl = $("[data-terminal]");
const groundingEl = $("[data-grounding]");

function escapeHtml(value) {
  return String(value).replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[ch]);
}

function sign(kind) {
  return kind === "added" ? "+" : kind === "removed" ? "-" : "";
}

function findingLines() {
  return new Set((state.data?.keptFindings || []).map((finding) => finding.line));
}

function visible(line) {
  if (state.filter === "changed") return line.kind === "added" || line.kind === "removed";
  if (state.filter === "unchanged") return line.kind === "unchanged";
  if (state.filter === "findings") return findingLines().has(line.newLine);
  return true;
}

function renderDiff() {
  const hits = findingLines();
  diffEl.innerHTML = state.data.diff.filter(visible).map((line) => {
    if (line.kind === "meta") return `<div class="row meta">${escapeHtml(line.text)}</div>`;
    const hit = hits.has(line.newLine) ? " hit-line" : "";
    return `<button class="row ${line.kind}${hit}" data-line="${line.newLine || ""}" type="button">
      <span class="ln">${line.oldLine || ""}</span>
      <span class="ln">${line.newLine || ""}</span>
      <span class="sign">${sign(line.kind)}</span>
      <code>${escapeHtml(line.text)}</code>
    </button>`;
  }).join("");
}

function findingCard(finding, kept) {
  const cls = kept ? "finding-card" : "finding-card muted-card";
  return `<button class="${cls}" data-jump="${finding.line}" type="button">
    <span class="badge ${finding.severity}">${escapeHtml(finding.severity)}</span>
    <b>${escapeHtml(finding.file)}:${finding.line}</b>
    <p>${escapeHtml(finding.category)} - ${escapeHtml(finding.message)}</p>
    <small>${Math.round(finding.confidence * 100)}% confidence${finding.why ? ` | ${escapeHtml(finding.why)}` : ""}</small>
  </button>`;
}

function renderFindings() {
  const kept = state.data.keptFindings;
  const keptKeys = new Set(kept.map((f) => `${f.file}:${f.line}:${f.category}`));
  $("[data-findings]").innerHTML = kept.length ? kept.map((f) => findingCard(f, true)).join("") : `<p class="empty">No kept findings. This commit would pass.</p>`;
  $("[data-raw]").innerHTML = state.data.rawFindings.map((f) => findingCard(f, keptKeys.has(`${f.file}:${f.line}:${f.category}`))).join("");
  $$("[data-jump]").forEach((button) => button.addEventListener("click", () => jumpToLine(button.dataset.jump)));
}

function renderGate() {
  const blocked = state.data.keptFindings.some((f) => f.severity === "blocker");
  gateEl.className = `gate ${blocked ? "blocked" : "clean"}`;
  gateEl.innerHTML = blocked
    ? `<span>Commit gate</span><strong>Blocked</strong><p>A blocker survived filtering, so glance exits 1.</p>`
    : `<span>Commit gate</span><strong>Allowed</strong><p>No blocker survived filtering, so the commit can continue.</p>`;
}

function renderStats() {
  Object.entries(state.data.stats).forEach(([key, value]) => {
    const el = $(`[data-stat="${key}"]`);
    if (el) el.textContent = value;
  });
}

function renderAll() {
  renderStats();
  renderGate();
  renderDiff();
  renderFindings();
  terminalEl.textContent = state.data.terminal;
  groundingEl.textContent = state.data.grounding || "No grounding file found.";
}

function jumpToLine(line) {
  state.filter = "all";
  $$(".filters button").forEach((button) => button.classList.toggle("active", button.dataset.filter === "all"));
  renderDiff();
  const target = $(`[data-line="${line}"]`);
  if (!target) return;
  target.scrollIntoView({ behavior: "smooth", block: "center" });
  target.classList.add("pulse");
  setTimeout(() => target.classList.remove("pulse"), 900);
}

async function runReview(diff = inputEl.value) {
  diffEl.innerHTML = `<div class="loading">Calling Go backend...</div>`;
  const response = await fetch("/api/review", {
    method: "POST",
    headers: { "content-type": "application/json", accept: "application/json" },
    body: JSON.stringify({ diff }),
  });
  if (!response.ok) throw new Error(`Go backend returned ${response.status}`);
  state.data = await response.json();
  inputEl.value = state.data.diffText;
  renderAll();
}

async function loadSample() {
  const response = await fetch("/api/sample-diff");
  state.sample = await response.text();
  inputEl.value = state.sample;
  await runReview(state.sample);
}

$$("[data-filter]").forEach((button) => {
  button.addEventListener("click", () => {
    state.filter = button.dataset.filter;
    $$("[data-filter]").forEach((item) => item.classList.toggle("active", item === button));
    renderDiff();
  });
});

$("[data-run]").addEventListener("click", () => runReview());
$("[data-reset]").addEventListener("click", () => {
  inputEl.value = state.sample;
  runReview(state.sample);
});

const reelText = [
  "The diff comes from the Go API, not hardcoded markup.",
  "Added and removed lines become first-class rows.",
  "Unchanged lines stay visible as context, or hide with one click.",
  "Local source proves the helper signature.",
  "The commit gate blocks only after filtering.",
];
let reelIndex = 0;
setInterval(() => {
  reelIndex = (reelIndex + 1) % reelText.length;
  $$("[data-step]").forEach((card) => card.classList.toggle("active", Number(card.dataset.step) === reelIndex));
  $("[data-reel-copy]").textContent = reelText[reelIndex];
}, 1500);

loadSample().catch((error) => {
  diffEl.innerHTML = `<div class="loading error">${escapeHtml(error.message)}</div>`;
});
