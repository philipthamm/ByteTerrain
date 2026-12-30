const $ = (s) => document.querySelector(s),
  el = (t) => document.createElement(t);
const paths = {
  drive: "M3 14h18l-3-10H6L3 14v6h18v-6 M7 17h1m3 0h1",
  down: "m6 9 6 6 6-6",
  back: "m10 5-7 7 7 7M3 12h17",
  install: "M10 3H4v15h16v-6M9 21h6M16 2v9m-4-4 4 4 4-4",
  scan: "M3 10V4h6M15 4h6v6M21 14v6h-6M9 20H3v-6M6 12h12",
  stop: "M5 5h14v14H5Z",
  history: "M3 4v6h6M3 10a9 9 0 1 1 1 7M12 7v5l3 2",
  download: "M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5",
  settings:
    "M3 7h3m6 0h9M3 17h9m6 0h3M6 7a3 3 0 1 0 6 0 3 3 0 1 0-6 0M12 17a3 3 0 1 0 6 0 3 3 0 1 0-6 0",
  pie: "M10 3a9 9 0 1 0 11 11H10ZM14 2v8h8a9 9 0 0 0-8-8",
  folder: "M2 5h7l3 3h10v12H2z",
  file: "M5 3h9l5 5v13H5zM14 3v6h5M9 13h6m-6 4h4",
  minus: "M5 12h14",
  plus: "M5 12h14M12 5v14",
  expand: "M3 9V3h6m6 0h6v6m0 6v6h-6m-6 0H3v-6",
  clock: "M3 12a9 9 0 1 0 18 0 9 9 0 1 0-18 0M12 7v5l4 2",
  close: "M6 6l12 12M6 18 18 6",
};
function icon(node, name, title) {
  node.innerHTML =
    '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="' +
    paths[name] +
    '"/></svg>';
  if (title) {
    node.title = title;
    node.setAttribute("aria-label", title);
  }
}
document
  .querySelectorAll("[data-icon]")
  .forEach((n) => icon(n, n.dataset.icon, n.title));
const map = $("#map"),
  ctx = el("canvas").getContext("2d"),
  target = $("#target"),
  tip = $("#tip"),
  dialog = $("#modal"),
  content = $("#content");
let state,
  current,
  report = null,
  trail = [],
  boxes = [],
  filter = "",
  zoom = 1,
  x = 0,
  y = 0,
  width,
  height,
  serial = 0;
function size(n) {
  let i = 0;
  while (n >= 1000 && i < 6) {
    i++;
    n /= 1000;
  }
  return (
    n.toFixed(i ? 1 : 0) + " " + ["B", "KB", "MB", "GB", "TB", "PB", "EB"][i]
  );
}
function button(parent, label, click) {
  const node = el("button");
  node.textContent = label;
  node.onclick = click;
  parent.append(node);
  return node;
}
function modal(title) {
  $("h2").textContent = title;
  content.replaceChildren();
  dialog.showModal();
}
$("dialog button").onclick = () => dialog.close();
function url(action, params = {}) {
  return (
    "/api/" +
    action +
    "?" +
    new URLSearchParams({ target: target.selectedIndex, ...params })
  );
}
async function post(action, params) {
  try {
    const res = await fetch(url(action, params), {
      method: "POST",
      headers: { "X-ByteTerrain": "1" },
    });
    if (!res.ok) throw Error(await res.text());
    dialog.close();
  } catch (e) {
    modal("Request failed");
    content.textContent = e.message;
  }
}
function download(name) {
  location.href = url("report", { name });
}
$("#download").onclick = () => download(report);
$("#history").onclick = () => {
  modal("Report history");
  for (const name of current.Reports || []) {
    const d = name.split("_");
    button(
      content,
      d[2].replace(/(....)(..)(..)/, "$1-$2-$3") +
        "  " +
        d[3].slice(0, 6).match(/../g).join(":") +
        " UTC  ·  SVG",
      () => download(name),
    );
  }
};
$("#scan").onclick = () => post(state.Active >= 0 ? "cancel" : "scan");
let installPrompt;
const standalone = () =>
  window.matchMedia("(display-mode: standalone)").matches ||
  navigator.standalone;
if ("serviceWorker" in navigator && window.isSecureContext) {
  navigator.serviceWorker
    .register("/sw.js", { updateViaCache: "none" })
    .catch((error) => console.warn("Offline launch unavailable", error));
}
window.addEventListener("beforeinstallprompt", (event) => {
  event.preventDefault();
  installPrompt = event;
});
window.addEventListener("appinstalled", () => {
  installPrompt = null;
  dialog.close();
});
async function installApp() {
  if (installPrompt) {
    const prompt = installPrompt;
    installPrompt = null;
    await prompt.prompt();
    dialog.close();
    return;
  }
  modal("Install ByteTerrain");
  if (!window.isSecureContext) {
    content.textContent = "Open ByteTerrain over trusted HTTPS to install it.";
    try {
      const res = await fetch("/app-config.json");
      const config = await res.json();
      if (config.httpsPort) {
        const url = new URL("/", location.href);
        url.protocol = "https:";
        url.port = config.httpsPort;
        button(content, "Open HTTPS", () => location.assign(url)).className =
          "primary";
      }
    } catch {}
    return;
  }
  content.textContent =
    "On iPhone or iPad, use Share → Add to Home Screen. In Chrome or Edge, open the browser menu and choose Install ByteTerrain or Install app.";
}
function setConnected(connected) {
  $("#offline").hidden = connected;
  $("#scan").disabled = !connected;
  $("#history").disabled = !connected || !current?.Reports?.length;
  $("#download").disabled = !connected || !report;
  if (!connected) $("#progress").hidden = true;
}
window.addEventListener("offline", () => setConnected(false));
if (!navigator.onLine) setConnected(false);
$("#settings").onclick = () => {
  modal("Settings");
  if (!standalone()) {
    const install = button(content, "", installApp);
    const glyph = el("i");
    icon(glyph, "install");
    install.append(glyph, "Install ByteTerrain");
  }
  if (!state || !$("#offline").hidden) return;

  const label = el("label");
  label.textContent = "Scan interval for all targets (1m, 6h, 24h)";
  const input = el("input");
  input.value = state.Interval || "1h";
  label.append(input);
  content.append(label);
  button(content, "Save", () =>
    post("settings", { interval: input.value }),
  ).className = "primary";
  button(content, "Disable automatic scans", () =>
    post("settings", { interval: "" }),
  );
};
const events = new EventSource("/events");
events.onerror = () => setConnected(false);
events.onmessage = (e) => {
  state = JSON.parse(e.data);
  setConnected(true);
  if (!target.length)
    for (const t of state.Targets) target.add(new Option(t.Path));
  update();
};
target.onchange = () => {
  report = null;
  update();
};
function update() {
  current = state.Targets[target.selectedIndex];
  const { Report, Free, Total, Bytes, Files, Error, Skipped, Time } = current;
  const active = state.Active >= 0;
  $("#progress").hidden = !active;
  if (active)
    $("#progress").textContent =
      "Scanning " +
      state.Targets[state.Active].Path +
      " · " +
      state.Files.toLocaleString("en-US") +
      " files · " +
      size(state.Bytes) +
      " · " +
      Math.max(0, Math.floor((Date.now() - Date.parse(state.Started)) / 1000)) +
      "s";
  icon(
    $("#scan"),
    active ? "stop" : "scan",
    active ? "Cancel scan" : "Scan now",
  );
  $("#error").textContent =
    Error || (Skipped ? Skipped + " entries skipped" : "");
  $("#used").textContent = Report ? size(Total - Free) : "—";
  $("#free").textContent = Report ? size(Free) : "—";
  $("#bytes").textContent = Report ? size(Bytes) : "—";
  $("#files").textContent = Report ? Files.toLocaleString("en-US") : "—";
  const percent = Total
    ? (((Total - Free) * 100) / Total).toFixed(1) + "%"
    : "";
  $("#percent").textContent = percent;
  $("#fill").style.width = percent || "0";
  $("#last").textContent = Report
    ? "Last scan " + new Date(Time).toLocaleTimeString("en-GB")
    : "No scan yet";
  $("#next").textContent = active
    ? "Scanning"
    : state.Interval
      ? "Next in " +
        Math.max(0, Math.ceil((Date.parse(state.Next) - Date.now()) / 60000)) +
        " min"
      : "Manual";
  $("#download").disabled = !Report;
  $("#history").disabled = !current.Reports?.length;
  if (Report !== report) {
    report = Report;
    resetTree();
    openFolder([]);
  }
}
let selected = null,
  selectedRow = null,
  treeRoot,
  activeParts = [],
  pathRevision = 0;
const pathField = $("#current-path"),
  copyPath = $("#copy-path"),
  copyStatus = $("#copy-status");
function fullPath(parts) {
  return parts.length
    ? current.Path.replace(/\/$/, "") + "/" + parts.join("/")
    : current.Path;
}
function setPath(parts) {
  activeParts = parts;
  pathField.textContent = fullPath(parts);
  copyPath.textContent = "Copy path";
  copyStatus.textContent = "";
  return ++pathRevision;
}
copyPath.onclick = async () => {
  const path = pathField.textContent,
    revision = pathRevision;
  let copied = false;
  try {
    await navigator.clipboard.writeText(path);
    copied = true;
  } catch {
    if (revision !== pathRevision) return;
    const range = document.createRange(),
      selection = window.getSelection();
    range.selectNodeContents(pathField);
    selection.removeAllRanges();
    selection.addRange(range);
    const copyText = (event) => {
      event.clipboardData.setData("text/plain", path);
      event.preventDefault();
    };
    document.addEventListener("copy", copyText);
    try {
      copied = document.execCommand("copy");
    } finally {
      document.removeEventListener("copy", copyText);
    }
  }
  if (revision !== pathRevision) return;
  copyPath.textContent = copied ? "Copied" : "Copy failed";
  copyStatus.textContent = copied
    ? "Path copied"
    : "Path selected for manual copying";
};
function markRow(row) {
  selectedRow?.classList.remove("selected");
  selectedRow?.querySelector(".name").removeAttribute("aria-current");
  selectedRow = row;
  row?.classList.add("selected");
  row?.querySelector(".name").setAttribute("aria-current", "true");
}
async function revealPath(parts) {
  const revision = setPath(parts);
  let entry = treeRoot;
  markRow(null);
  for (const name of parts) {
    if (!entry || revision !== pathRevision) return;
    const parent = entry;
    parent.setExpanded(true);
    entry = await parent.findChild(name, revision);
  }
  if (!entry || revision !== pathRevision) return;
  markRow(entry.row);
  if (entry.node.Folder) entry.setExpanded(true);
  const tree = $("#tree"),
    bounds = tree.getBoundingClientRect(),
    row = entry.row.getBoundingClientRect();
  if (row.top < bounds.top) tree.scrollTop += row.top - bounds.top;
  if (row.bottom > bounds.bottom) tree.scrollTop += row.bottom - bounds.bottom;
  return entry;
}
function choose(node, row, parents) {
  const parts = node.ID ? [...parents, node].map((n) => n.Name) : [];
  setPath(parts);
  markRow(row);
  selected = { ...node, parents };
  if (
    boxes.some((b) => b.ID === node.ID && node.ID && b.W >= 8 && b.H >= 8) ||
    (!node.ID && !trail.length && $("#detail").hidden && boxes.length)
  ) {
    ++serial;
    filter = "";
    zoom = 1;
    x = y = 0;
    tip.hidden = true;
    legend();
    draw();
  } else openFolder(parents, true);
}
function resetTree() {
  selected = null;
  markRow(null);
  $("#directory").hidden = !report;
  const root = $("#tree");
  root.replaceChildren();
  root.scrollTop = 0;
  treeRoot = report
    ? addEntry(
        root,
        { ID: 0, Name: current.Path, Bytes: current.Bytes, Folder: true },
        [],
      )
    : null;
}
function addEntry(parent, node, parents) {
  const row = el("div"),
    name = el("div"),
    children = el("div");
  row.className = "entry";
  row.style.setProperty("--level", node.ID ? parents.length + 1 : 0);
  row.dataset.id = node.ID;
  name.className = "entry-name";
  row.append(name);
  parent.append(row, children);
  children.hidden = true;
  const entries = new Map();
  const branch = node.ID ? [...parents, node] : parents;
  let nextOffset = 0,
    pending;
  function populate() {
    return (pending ??= loadPage().finally(() => (pending = null)));
  }
  async function loadPage() {
    const offset = nextOffset;
    const more = children.querySelector(":scope > .more");
    try {
      const res = await fetch(url("tree", { id: node.ID, offset, report }));
      if (!res.ok) throw Error(await res.text());
      const page = await res.json();
      if (!row.isConnected) return;
      more?.remove();
      for (const item of page.items)
        entries.set(item.Name, addEntry(children, item, branch));
      nextOffset = page.more ? offset + page.items.length : null;
      if (page.more)
        button(children, "Show more", populate).className = "more";
      if (!page.items.length && offset === 0) {
        toggle.disabled = true;
        toggle.title = "Empty folder";
        toggle.setAttribute("aria-expanded", "false");
        children.hidden = true;
      }
      return true;
    } catch (error) {
      if (row.isConnected) {
        more?.remove();
        button(children, "Retry", populate).className = "more";
      }
    }
  }
  async function findChild(name, revision) {
    while (
      revision === pathRevision &&
      !entries.has(name) &&
      nextOffset !== null
    ) {
      if (!(await populate())) break;
    }
    return entries.get(name);
  }
  let toggle;
  function setExpanded(expanded) {
    if (toggle.disabled || children.hidden === !expanded) return;
    children.hidden = !expanded;
    toggle.setAttribute("aria-expanded", String(expanded));
    icon(toggle, "down", (expanded ? "Collapse " : "Expand ") + node.Name);
    if (nextOffset === 0 && expanded) populate();
  }
  if (node.Folder) {
    toggle = button(name, "", () => {
      setExpanded(children.hidden);
      if (
        children.hidden &&
        activeParts.length > branch.length &&
        branch.every((ancestor, i) => ancestor.Name === activeParts[i])
      )
        choose(node, row, parents);
    });
    toggle.className = "toggle";
    toggle.setAttribute("aria-expanded", "false");
    icon(toggle, "down", "Expand " + node.Name);
  } else name.append(Object.assign(el("span"), { className: "indent" }));
  const select = button(name, "", () => choose(node, row, parents));
  select.className = "name";
  const symbol = el("i");
  icon(symbol, node.Folder ? "folder" : "file");
  if (node.Folder) symbol.dataset.folder = "";
  else symbol.style.color = node.Color;
  const label = el("span");
  label.textContent = node.Name;
  select.title = node.Name;
  select.append(symbol, label);
  const amount = el("span");
  amount.textContent = size(node.Bytes);
  const percent = current.Bytes ? (100 * node.Bytes) / current.Bytes : 0;
  const share = el("div"),
    bar = el("div"),
    level = el("div"),
    value = el("span");
  share.className = "share";
  bar.className = "bar";
  level.style.width = percent + "%";
  bar.append(level);
  value.textContent =
    percent > 0 && percent < 0.01 ? "<0.01%" : percent.toFixed(2) + "%";
  share.append(bar, value);
  row.append(amount, share);
  row.onclick = (e) => {
    if (!e.target.closest("button")) select.click();
  };
  return { node, row, parents, findChild, setExpanded };
}
$("#detail").onclick = () => openFolder(trail);
function openFolder(next, fromTree = false) {
  if (!fromTree) {
    selected = null;
    revealPath(next.map((node) => node.Name));
  }
  $("#detail").hidden = true;
  trail = next;
  filter = "";
  zoom = 1;
  x = y = 0;
  tip.hidden = true;
  const crumbs = $("#crumbs");
  crumbs.replaceChildren();
  button(crumbs, current.Path, () => openFolder([]));
  trail.forEach((b, i) => {
    crumbs.append("›");
    button(crumbs, b.Name, () => openFolder(trail.slice(0, i + 1)));
  });
  crumbs.scrollLeft = crumbs.scrollWidth;
  $("#back").disabled = !trail.length;
  boxes = [];
  draw();
  load();
}
$("#back").onclick = () => openFolder(trail.slice(0, -1));
async function load() {
  const request = ++serial;
  if (!width || !report) {
    $("#empty").hidden = false;
    $("#empty").textContent = "Waiting for scan";
    $("#legend").replaceChildren();
    return;
  }
  const sameParent =
    selected?.parents &&
    (selected.parents.at(-1)?.ID || 0) === (trail.at(-1)?.ID || 0);
  try {
    const res = await fetch(
      url("map", {
        width,
        height,
        id: trail.at(-1)?.ID || 0,
        focus: sameParent ? selected?.ID || 0 : 0,
        report,
      }),
    );
    if (!res.ok) throw Error(await res.text());
    const data = await res.json();
    if (request !== serial) return;
    if (
      selected?.parents &&
      !sameParent &&
      !data.some((b) => b.ID === selected.ID && b.W >= 8 && b.H >= 8)
    ) {
      openFolder(selected.parents, true);
      return;
    }
    boxes = data;
    $("#detail").hidden = res.headers.get("X-ByteTerrain-View") !== "detail";
    $("#empty").hidden = !!boxes.length || !!selected;
    $("#empty").textContent = "No allocated files";
    legend();
    draw();
  } catch (e) {
    if (request === serial) $("#error").textContent = e.message;
  }
}
new ResizeObserver(() => {
  width = map.clientWidth;
  height = map.clientHeight;
  map.setAttribute("viewBox", "0 0 " + width + " " + height);
  zoom = 1;
  x = y = 0;
  load();
}).observe(map);
function legend() {
  const groups = new Map();
  for (const b of boxes)
    if (b.Group && !groups.has(b.Group)) groups.set(b.Group, b.Color);
  const root = $("#legend");
  root.replaceChildren();
  for (const [name, col] of groups) {
    const n = button(root, name, () => {
      filter = filter === name ? "" : name;
      legend();
      draw();
    });
    const dot = el("span");
    dot.style.background = col;
    n.prepend(dot);
    n.classList.toggle("on", name === filter);
  }
}
function draw() {
  map.replaceChildren();
  x = Math.max(width * (1 - zoom), Math.min(0, x));
  y = Math.max(height * (1 - zoom), Math.min(0, y));
  function shape(type, attrs, content) {
    const elem = document.createElementNS("http://www.w3.org/2000/svg", type);
    for (const [key, val] of Object.entries(attrs)) elem.setAttribute(key, val);
    if (content !== undefined) elem.textContent = content;
    map.append(elem);
    return elem;
  }
  function text(label, left, base, font, fill, limit) {
    ctx.font = font;
    let value = label.slice(0, 100);
    if (ctx.measureText(value).width > limit || value !== label) {
      while (value && ctx.measureText(value + "…").width > limit)
        value = value.slice(0, -1);
      value += "…";
    }
    const e = shape("text", { x: left, y: base, fill }, value);
    e.style.font = font;
  }
  let focus;
  for (const b of boxes) {
    const l = b.X * zoom + x + 1,
      t = b.Y * zoom + y + 1,
      w = b.W * zoom - 2,
      h = b.H * zoom - 2;
    if (w <= 0 || h <= 0) continue;
    if (selected?.ID === b.ID && b.ID)
      focus = { x: l, y: t, width: w, height: h };
    const fill = b.Folder
      ? "#eef2f6"
      : filter && filter !== b.Group
        ? "#eff2f5"
        : b.Color;
    shape("rect", {
      x: l,
      y: t,
      width: w,
      height: h,
      fill,
      rx: b.Folder ? 8 : 2,
    });
    if (b.Folder) {
      if (!b.Header) continue;
      const title =
        trail.length || current.Path !== "/" ? b.Name : "/" + b.Name;
      const amount = size(b.Bytes);
      ctx.font = "600 12px system-ui";
      const reserve = w >= 134 ? ctx.measureText(amount).width + 12 : 0;
      if (reserve)
        text(amount, l + w - reserve, t + 23, ctx.font, "#515d6b", reserve);
      text(
        title,
        l + 9,
        t + 23,
        "bold 14px system-ui",
        "#202732",
        w - reserve - 18,
      );
      continue;
    }
    if (b.Depth > 0 && zoom === 1 && selected?.ID !== b.ID) continue;
    if (w < 54 || h < 26 || (filter && filter !== b.Group)) continue;
    const ink = ["Databases", "System"].includes(b.Group) ? "white" : "#182330";
    text(b.Name, l + 8, t + 18, "600 13px system-ui", ink, w - 16);
    if (h > 46 && w > 76)
      text(size(b.Bytes), l + 8, t + 36, "12px system-ui", ink, w - 16);
  }
  if (!selected || !width || !height || (!boxes.length && selected.Bytes))
    return;
  if (!selected.ID)
    focus = { x: 3, y: 3, width: width - 6, height: height - 6 };
  if (!focus) {
    // A grouped or empty entry has no standalone rectangle at this scale.
    // Label it explicitly instead of outlining unrelated files.
    const w = Math.min(340, width - 18);
    focus = { x: (width - w) / 2, y: height / 2 - 32, width: w, height: 64 };
    shape("rect", { ...focus, rx: 9, fill: "white" });
    text(
      selected.Name,
      focus.x + 14,
      focus.y + 25,
      "bold 14px system-ui",
      "#202732",
      w - 28,
    );
    text(
      size(selected.Bytes) +
        (selected.Bytes ? " · Grouped in this view" : " · No allocated space"),
      focus.x + 14,
      focus.y + 46,
      "12px system-ui",
      "#515d6b",
      w - 28,
    );
  }
  shape("path", {
    d:
      "M0 0H" +
      width +
      "V" +
      height +
      "H0Z M" +
      focus.x +
      " " +
      focus.y +
      "h" +
      focus.width +
      "v" +
      focus.height +
      "h-" +
      focus.width +
      "Z",
    "fill-rule": "evenodd",
    fill: "#17202f",
    opacity: ".19",
  });
  shape("rect", {
    ...focus,
    rx: 7,
    fill: "none",
    stroke: "white",
    "stroke-width": 6,
  });
  shape("rect", {
    ...focus,
    rx: 7,
    fill: "none",
    stroke: "#ff8610",
    "stroke-width": 3,
    id: "selection",
    "data-id": selected.ID,
  });
}
function scale(f, cx = width / 2, cy = height / 2) {
  const old = zoom;
  zoom = Math.min(12, Math.max(1, zoom * f));
  x = cx - ((cx - x) * zoom) / old;
  y = cy - ((cy - y) * zoom) / old;
  tip.hidden = true;
  draw();
}
$("#plus").onclick = () => scale(1.5);
$("#minus").onclick = () => scale(1 / 1.5);
$("#expand").onclick = () => {
  const p = $("#panel");
  if (document.fullscreenElement) document.exitFullscreen();
  else if (p.requestFullscreen) p.requestFullscreen();
  else p.classList.toggle("full");
};
function hit(e) {
  const px = (e.offsetX - x) / zoom,
    py = (e.offsetY - y) / zoom;
  return boxes.findLast(
    (b) => px >= b.X && py >= b.Y && px < b.X + b.W && py < b.Y + b.H,
  );
}
const pointers = new Map();
let moved, start;
function distance() {
  const [a, b] = pointers.values();
  return Math.hypot(a.offsetX - b.offsetX, a.offsetY - b.offsetY);
}
map.onpointerdown = (e) => {
  map.setPointerCapture(e.pointerId);
  pointers.set(e.pointerId, e);
  start = e;
  moved = pointers.size > 1;
  tip.hidden = true;
};
map.onpointermove = (e) => {
  const prev = pointers.get(e.pointerId);
  if (prev) {
    if (pointers.size === 2) {
      const d = distance();
      pointers.set(e.pointerId, e);
      if (d) scale(distance() / d, e.offsetX, e.offsetY);
      return;
    }
    pointers.set(e.pointerId, e);
    if (Math.hypot(e.clientX - start.clientX, e.clientY - start.clientY) > 5)
      moved = true;
    if (moved) {
      x += e.clientX - prev.clientX;
      y += e.clientY - prev.clientY;
      draw();
    }
    return;
  }
  const b = hit(e);
  tip.hidden = !b;
  if (!b) return;
  tip.textContent = b.Path + "\n" + size(b.Bytes);
  tip.style.left =
    Math.max(0, Math.min(width - tip.offsetWidth, e.offsetX + 12)) + "px";
  tip.style.top =
    Math.max(0, Math.min(height - tip.offsetHeight, e.offsetY + 12)) + "px";
};
map.onpointerleave = () => (tip.hidden = true);
map.onpointercancel = (e) => pointers.delete(e.pointerId);
map.onpointerup = async (e) => {
  pointers.delete(e.pointerId);
  if (moved) return;
  const b = hit(e);
  if (!b) return;
  const folder = b.Folder
    ? b
    : !b.ID && boxes.find(
        (a) =>
          a.Folder &&
          a.Depth === 0 &&
          e.offsetX >= a.X * zoom + x &&
          e.offsetX < (a.X + a.W) * zoom + x &&
          e.offsetY >= a.Y * zoom + y &&
          e.offsetY < (a.Y + a.H) * zoom + y,
      );
  if (folder) {
    openFolder([...trail, folder]);
    return;
  }
  const parts = [...trail.map((n) => n.Name), ...b.Path.split("/")];
  if (b.ID) {
    selected = b;
    draw();
    const revealing = revealPath(parts);
    const revision = pathRevision;
    const entry = await revealing;
    if (revision !== pathRevision) return;
    if (entry?.node.Folder) {
      openFolder([...entry.parents, entry.node]);
      return;
    }
  }
  modal(b.Name);
  content.textContent =
    (b.ID ? fullPath(parts) + "\n" : "") + size(b.Bytes) + " · " + b.Group;
};
