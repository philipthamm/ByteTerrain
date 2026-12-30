const $ = (s) => document.querySelector(s),
  el = (t) => document.createElement(t);
const paths = {
  drive: "M3 14h18l-3-10H6L3 14v6h18v-6 M7 17h1m3 0h1",
  down: "m6 9 6 6 6-6",
  back: "m10 5-7 7 7 7M3 12h17",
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
const canvas = $("canvas"),
  ctx = canvas.getContext("2d"),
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
$("#settings").onclick = () => {
  modal("Scan schedule");
  const label = el("label");
  label.textContent = "Interval for all targets (1m, 6h, 24h)";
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
events.onerror = () => ($("#error").textContent = "Reconnecting…");
events.onmessage = (e) => {
  state = JSON.parse(e.data);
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
    openFolder([]);
  }
}
function openFolder(next) {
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
  try {
    const res = await fetch(
      url("map", { width, height, id: trail.at(-1)?.ID || 0, report }),
    );
    if (!res.ok) throw Error(await res.text());
    const data = await res.json();
    if (request !== serial) return;
    boxes = data;
    $("#empty").hidden = !!boxes.length;
    $("#empty").textContent = "No allocated files";
    legend();
    draw();
  } catch (e) {
    if (request === serial) $("#error").textContent = e.message;
  }
}
new ResizeObserver(() => {
  width = canvas.clientWidth;
  height = canvas.clientHeight;
  canvas.width = width * devicePixelRatio;
  canvas.height = height * devicePixelRatio;
  zoom = 1;
  x = y = 0;
  load();
}).observe(canvas);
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
  ctx.setTransform(devicePixelRatio, 0, 0, devicePixelRatio, 0, 0);
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, width, height);
  x = Math.max(width * (1 - zoom), Math.min(0, x));
  y = Math.max(height * (1 - zoom), Math.min(0, y));
  for (const b of boxes) {
    const l = b.X * zoom + x + 1,
      t = b.Y * zoom + y + 1,
      w = b.W * zoom - 2,
      h = b.H * zoom - 2;
    if (w <= 0 || h <= 0) continue;
    ctx.fillStyle = b.Folder
      ? "#eef2f6"
      : filter && filter !== b.Group
        ? "#eff2f5"
        : b.Color;
    ctx.beginPath();
    ctx.roundRect(l, t, w, h, Math.min(b.Folder ? 8 : 2, w / 8, h / 8));
    ctx.fill();
    if (b.Folder) {
      if (!b.Header) continue;
      const title =
        trail.length || current.Path !== "/" ? b.Name : "/" + b.Name;
      const right = l + w - 9;
      const baseline = t + 23;
      ctx.fillStyle = "#515d6b";
      ctx.font = "600 12px system-ui";
      const amount = size(b.Bytes);
      const reserve = w >= 134 ? ctx.measureText(amount).width + 12 : 0;
      if (reserve) ctx.fillText(amount, right - reserve + 12, baseline);
      ctx.fillStyle = "#202732";
      ctx.font = "bold 14px system-ui";
      let text = title;
      while (text && ctx.measureText(text + "…").width > w - reserve - 18)
        text = text.slice(0, -1);
      ctx.fillText(text + (text === title ? "" : "…"), l + 9, baseline);
      continue;
    }
    if (b.Depth > 0 && zoom === 1) continue;
    if (w < 54 || h < 26 || (filter && filter !== b.Group)) continue;
    ctx.fillStyle = ["Databases", "System"].includes(b.Group)
      ? "white"
      : "#182330";
    ctx.font = "600 13px system-ui";
    let label = b.Name.slice(0, 90);
    while (label.length && ctx.measureText(label + "…").width > w - 16)
      label = label.slice(0, -1);
    ctx.fillText(label + (label === b.Name ? "" : "…"), l + 8, t + 18);
    if (h > 46 && w > 76) {
      ctx.font = "12px system-ui";
      ctx.fillText(size(b.Bytes), l + 8, t + 36);
    }
  }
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
canvas.onpointerdown = (e) => {
  canvas.setPointerCapture(e.pointerId);
  pointers.set(e.pointerId, e);
  start = e;
  moved = pointers.size > 1;
  tip.hidden = true;
};
canvas.onpointermove = (e) => {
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
canvas.onpointerleave = () => (tip.hidden = true);
canvas.onpointercancel = (e) => pointers.delete(e.pointerId);
canvas.onpointerup = (e) => {
  pointers.delete(e.pointerId);
  if (moved) return;
  const b = hit(e);
  if (!b) return;
  const folder = boxes.find(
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
  modal(b.Name);
  content.textContent =
    [current.Path, ...trail.map((a) => a.Name), b.Name]
      .join("/")
      .replace(/^\/\//, "/") +
    "\n" +
    size(b.Bytes) +
    " · " +
    b.Group;
};
