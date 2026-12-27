"use strict";

const token = location.hash.slice(1);
const byId = id => document.getElementById(id);
const stateNames = {
  disconnected: "No sessions connected", idle: "Sessions idle", working: "Sessions working",
  attention: "Waiting on you", finished: "Ready for next task"
};
const headlines = {
  disconnected: "No agent sessions yet", idle: "Your sessions are idle", working: "Your agents are working",
  attention: "A session is waiting for you", finished: "A session is ready for another task"
};
const descriptions = {
  disconnected: "Start an agent session to connect it to your key.",
  idle: "Your connected agents are waiting for instructions.",
  working: "Your agents are moving through their tasks.",
  attention: "Press the key to visit permissions first, then questions, then sessions that are ready.",
  finished: "Press the key to jump to a session that’s ready for more work."
};
const effectNames = {solid:"Solid", blink:"Blink", pulse:"Pulse", double:"Double", off:"Off"};
const waveforms = {solid:"M1 6H37",blink:"M1 3H9V10H18V3H26V10H37",pulse:"M1 8C7 8 8 2 13 2S19 10 23 10 29 3 37 3",double:"M1 3H6V10H11V3H16V10H37",off:"M1 10H37"};
const actions = {dashboard:"press opens dashboard", priority:"press cycles by priority", all:"press cycles all", waiting:"press cycles waiting", finished:"press cycles finished", none:"press does nothing"};
const presets = ["#E5484D","#F5A524","#FFE14D","#30A46C","#12A594","#3E63DD","#8E4EC6","#E93D82","#F2F2F2"];
const filterNames = {all:"All", attention:"Waiting", finished:"Finished", working:"Working"};
const rank = {attention:0, finished:2, working:3, idle:4};
let page = "dashboard", selected = "attention", filter = "all", snapshot = null, config, defaults, lastRows = "";
let changes = Promise.resolve(), scheduled = 0;

function node(tag, className, text) {
  const item = document.createElement(tag);
  if (className) item.className = className;
  if (text !== undefined) item.textContent = text;
  return item;
}

async function request(path, body, method = "POST") {
  const headers = {"X-Agent-Key": token};
  const options = {headers};
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    options.method = method;
    options.body = JSON.stringify(body);
  }
  const res = await fetch("/api/" + path, options);
  if (!res.ok) throw new Error((await res.text()).trim());
  return res.status === 204 ? undefined : res.json();
}

function styleLight(element, style, quiet = false) {
  element.style.setProperty("--light", style.rgb);
  element.style.setProperty("--period", style.period_ms + "ms");
  element.style.setProperty("--brightness", style.brightness / 100);
  element.dataset.effect = quiet ? "off" : style.effect;
}

function makeDevice(parent) {
  const device = node("div","device");
  device.setAttribute("aria-hidden","true");
  const plug = node("div","plug"); plug.append(node("i"),node("i"));
  const body = node("div","key-body"), glow = node("div","key-glow animated");
  const top = node("div","key-top"), dish = node("div","key-dish"), dot = node("i","led animated");
  dish.append(dot); top.append(dish); body.append(glow,top); device.append(plug,body);
  parent.append(device);
  return [glow,dot];
}
const heroLights = makeDevice(byId("hero-device")), editorLights = makeDevice(byId("editor-device"));

function moveTo(next) {
  page = next;
  const home = page === "dashboard";
  byId("dashboard").hidden = !home;
  byId("prefs").hidden = home;
  byId("settings").hidden = !home;
  byId("back").hidden = home;
  byId("board").hidden = !home;
  byId("breadcrumb").hidden = home;
  for (const item of document.querySelectorAll("[data-view]")) item.hidden = item.dataset.view !== page;
  for (const button of byId("nav").querySelectorAll("button")) {
    if (button.dataset.page === page) button.setAttribute("aria-current","page");
    else button.removeAttribute("aria-current");
  }
  if (page === "lights") renderEditor();
  window.scrollTo(0,0);
}

function styleSummary(style) {
  return [effectNames[style.effect],style.rgb].join(" ") + " · " + actions[style.press];
}

function requestAction(kind, key) {
  return request("action", {kind, key}).then(refresh).catch(error => {
    byId("notice").textContent = error.message;
    byId("notice").hidden = false;
  });
}

async function chooseWindow(session) {
  const picker = byId("picker");
  byId("picker-title").textContent = session.title;
  byId("picker-state").textContent = "Finding windows…";
  byId("windows").replaceChildren();
  picker.showModal();
  try {
    const windows = await request("windows");
    byId("picker-state").textContent = windows.length ? "" : "No available windows found.";
    for (const window of windows) {
      const item = node("li"), button = node("button", "", [window.title, window.app].filter(Boolean).join(" · "));
      button.onclick = async () => {
        try {
          await request("link",{key:session.key,window:window.id});
          picker.close();
          refresh();
        } catch (error) { byId("picker-state").textContent = error.message; }
      };
      item.append(button);
      byId("windows").append(item);
    }
  } catch (error) { byId("picker-state").textContent = error.message; }
}

const expandedGroups = new Set();

function sessionRow(session) {
  const row = node("li","session" + (session.state === "attention" ? " waiting" : ""));
  const info = node("div","session-info"), dot = node("i","led animated"), text = node("div");
  styleLight(dot,config.states[session.state]);
  const title = node("div");
  title.append(node("strong","",session.title),node("code","",session.key[2].slice(-12)));
  const meta = node("p");
  meta.append(document.createTextNode([session.agent,session.env].join(" · ") + " · "),
              node("span",session.state === "attention" ? "alert-text" : "",session.status));
  if (session.state === "working") {
    const elapsed = node("span");
    elapsed.dataset.since = session.since;
    meta.append(elapsed);
  }
  text.append(title,meta); info.append(dot,text); row.append(info);

  const actionsRow = node("div","session-actions");
  if (session.window) {
    const change = node("button","chip window-chip",session.window);
    change.title = "Change linked window";
    change.onclick = () => chooseWindow(session);
    const go = node("button",session.state === "attention" ? "primary" : "", "Go to window");
    go.onclick = () => requestAction("focus",session.key);
    actionsRow.append(change,go);
  } else {
    const hint = node("span",session.closed_window ? "window-closed" : "", session.closed_window ? "Window closed" : "No window linked");
    if (session.closed_window) hint.title = session.closed_window;
    const button = node("button","choose","Choose window");
    button.onclick = () => chooseWindow(session);
    actionsRow.append(hint,button);
  }
  const dismiss = node("button", "", "Remove");
  dismiss.title = "Hide this session from agent-key";
  dismiss.onclick = () => requestAction("dismiss", session.key);
  actionsRow.append(dismiss);
  row.append(actionsRow);
  return row;
}

function renderDashboard() {
  if (!snapshot || !config) return;
  const {state,sessions,dnd} = snapshot, style = config.states[state];
  const board = byId("board");
  board.title = snapshot.board;
  if (snapshot.board.includes("timed out") || snapshot.board.includes("NeoKey did not answer") || snapshot.board.includes("NeoKey stopped acknowledging")) board.textContent = "NeoKey not responding";
  else if (snapshot.board.includes("Permission denied")) board.textContent = "NeoKey access denied";
  else board.textContent = snapshot.board.replace("Connected on ", "NeoKey Trinkey on ");
  const connected = snapshot.board.startsWith("Connected on ");
  board.classList.toggle("online",connected);
  const lightingStatus = snapshot.rgb ? " · Custom lighting supported" : " · Update the firmware for custom lighting";
  byId("device-info").textContent = snapshot.board + (connected ? lightingStatus : "");
  byId("dnd").checked = dnd;
  const marker = node("i","led"); styleLight(marker,style,dnd);
  byId("hero-label").replaceChildren(marker,document.createTextNode(dnd ? "Do not disturb" : effectNames[style.effect] + " · " + style.rgb));
  byId("status").textContent = headlines[state];
  byId("description").textContent = descriptions[state];
  byId("next").textContent = snapshot.next ? "Next press → " + snapshot.next + (snapshot.next_window ? " in " + snapshot.next_window : "") : "Next press → " + (style.press === "none" ? "No action" : "Dashboard");
  byId("notice").textContent = snapshot.notice;
  byId("notice").hidden = !snapshot.notice;
  heroLights.forEach(i => styleLight(i,style,dnd));
  byId("count").textContent = sessions.length;
  byId("empty").hidden = sessions.length !== 0;
  byId("sessions").hidden = sessions.length === 0;
  byId("filters").hidden = sessions.length === 0;

  const visible = sessions.filter(s => filter === "all" || s.state === filter).sort((a,b) =>
    rank[a.state] - rank[b.state] || Number(a.status === "Question waiting") - Number(b.status === "Question waiting"));
  const current = JSON.stringify([state,filter,config.states,sessions]);
  if (current !== lastRows) {
    const filters = Object.entries(filterNames).map(([key,name]) => {
      const count = sessions.filter(s => s.state === key).length;
      const button = node("button", "", key === "all" ? name : name + " " + count);
      button.setAttribute("aria-pressed",String(filter === key));
      button.onclick = () => { filter = key; renderDashboard(); };
      return button;
    });
    byId("filters").replaceChildren(...filters);
    const key = row => JSON.stringify(row.key);
    const byKey = new Map(sessions.map(row => [key(row), row]));
    const parentOf = row => row.parent ? byKey.get(JSON.stringify([...row.key.slice(0, 2), row.parent])) : undefined;
    const parents = new Map();
    for (const row of sessions) {
      const seen = new Set([key(row)]);
      const parent = parentOf(row);
      let cycle = false;
      for (let ancestor = parent; ancestor; ancestor = parentOf(ancestor)) {
        if (seen.has(key(ancestor))) { cycle = true; break; }
        seen.add(key(ancestor));
      }
      if (parent && !cycle) parents.set(key(row), parent);
    }
    const included = new Map();
    for (const row of visible) {
      for (let ancestor = row; ancestor && !included.has(key(ancestor)); ancestor = parents.get(key(ancestor))) {
        included.set(key(ancestor), ancestor);
      }
    }
    const waitingGroups = new Set();
    for (const row of visible) {
      if (row.state !== "attention") continue;
      for (let ancestor = parents.get(key(row)); ancestor; ancestor = parents.get(key(ancestor))) {
        waitingGroups.add(key(ancestor));
      }
    }
    const roots = [], children = new Map();
    for (const row of included.values()) {
      const parent = parents.get(key(row));
      if (!parent) {
        roots.push(row);
      } else {
        const id = key(parent);
        if (!children.has(id)) children.set(id, []);
        children.get(id).push(row);
      }
    }
    function renderGroup(row) {
      const id = key(row), members = children.get(id);
      const card = sessionRow(row);
      if (!members) return card;
      const wrapper = node("li");
      const header = node("ul");
      header.append(card);
      wrapper.append(header);
      const details = node("details", "subagent-group");
      details.open = expandedGroups.has(id) || waitingGroups.has(id);
      details.addEventListener("toggle", () => details.open ? expandedGroups.add(id) : expandedGroups.delete(id));
      details.append(node("summary", "", "Subagents · " + members.length + (waitingGroups.has(id) ? " · Waiting" : "")));
      const list = node("ul");
      list.append(...members.map(renderGroup));
      details.append(list);
      wrapper.append(details);
      return wrapper;
    }
    const rows = roots.map(renderGroup);
    if (rows.length === 0 && sessions.length !== 0) rows.push(node("li","empty","No sessions in this state."));
    byId("sessions").replaceChildren(...rows);
    lastRows = current;
  }
}

async function refresh() {
  try {
    snapshot = await request("status");
    renderDashboard();
    for (const timer of document.querySelectorAll("[data-since]")) {
      const elapsed = Math.max(0, Math.floor((Date.now() - Date.parse(timer.dataset.since)) / 1000));
      timer.textContent = " · " + Math.floor(elapsed/60) + "m " + elapsed%60 + "s";
    }
  } catch (error) {
    byId("status").textContent = "Helper unavailable";
    byId("description").textContent = error.message || "Run agentkey show to reconnect.";
  }
}

function sendConfig(save = false, preview = "", notice = "settings-notice") {
  clearTimeout(scheduled);
  const data = JSON.parse(JSON.stringify(config));
  changes = changes.then(() => request("lights",{config:data,save,preview},"PUT")).then(() => {
    let message = "";
    if (save) message = "Saved";
    else if (preview) message = snapshot?.rgb ? "Preview sent to the key" : "Connect a key with current firmware for LED preview.";
    byId(notice).textContent = message;
  }).catch(error => { byId(notice).textContent = error.message; });
}

function renderEditor(syncHex = true) {
  if (!config) return;
  const style = config.states[selected];
  const buttons = Object.entries(stateNames).map(([key,label]) => {
    const row = node("button");
    row.setAttribute("aria-pressed",String(selected === key));
    row.onclick = () => {
      selected = key;
      renderEditor();
      sendConfig(false,selected);
    };
    const cap = node("span","mini-cap"), dot = node("i","led animated"), text = node("span");
    styleLight(dot,config.states[key]); cap.append(dot);
    text.append(node("strong","",label),node("small","",styleSummary(config.states[key])));
    row.append(cap,text);
    return row;
  });
  byId("state-list").replaceChildren(...buttons);
  editorLights.forEach(i => styleLight(i,style));
  byId("preview-title").textContent = stateNames[selected];
  byId("preview-detail").textContent = styleSummary(style);
  if (syncHex) byId("hex").value = style.rgb;
  byId("color").value = style.rgb.toLowerCase();
  for (const [i,channel] of ["red","green","blue"].entries()) {
    const value = parseInt(style.rgb.slice(1+2*i,3+2*i),16);
    byId(channel).value = value;
    byId(channel+"-value").textContent = value;
  }
  for (const button of byId("swatches").children) button.setAttribute("aria-pressed",String(button.title === style.rgb));
  for (const button of byId("effects").children) button.setAttribute("aria-pressed",String(button.value === style.effect));
  byId("period").value = style.period_ms;
  byId("period").disabled = ["solid","off"].includes(style.effect);
  byId("period-value").textContent = (style.period_ms/1000).toFixed(1) + " s";
  byId("brightness").value = style.brightness;
  byId("brightness-value").textContent = style.brightness + "%";
  byId("press-choice").value = style.press;
}

function edit(values, syncHex = true) {
  Object.assign(config.states[selected],values);
  renderEditor(syncHex);
  renderDashboard();
  clearTimeout(scheduled);
  scheduled = setTimeout(() => sendConfig(false, selected), 130);
}

function initControls() {
  for (const preset of presets) {
    const button = node("button");
    button.title = preset;
    button.setAttribute("aria-label","Set color to " + preset);
    button.style.setProperty("--light",preset);
    button.onclick = () => edit({rgb:preset});
    byId("swatches").append(button);
  }
  for (const [effect,label] of Object.entries(effectNames)) {
    const button = node("button"); button.value = effect;
    const svg = document.createElementNS("http://www.w3.org/2000/svg","svg");
    svg.setAttribute("viewBox","0 0 38 14");
    svg.setAttribute("aria-hidden","true");
    const path = document.createElementNS("http://www.w3.org/2000/svg","path");
    path.setAttribute("d",waveforms[effect]); svg.append(path);
    button.append(svg,document.createTextNode(label));
    button.onclick = () => edit({effect});
    byId("effects").append(button);
  }
  for (const [id,name,min,max] of [["gamma","Gamma",1,4],["gain0","Red gain",.1,2],["gain1","Green gain",.1,2],["gain2","Blue gain",.1,2]]) {
    const label = node("label","",name), input = node("input");
    input.id = id; input.type = "number"; input.min = min; input.max = max; input.step = ".05";
    input.value = id === "gamma" ? config.gamma : config.gain[Number(id[4])];
    label.append(input); byId("calibration").append(label);
  }
  byId("save-calibration").onclick = () => {
    const inputs = Array.from(byId("calibration").querySelectorAll("input"));
    if (!inputs.every(input => input.reportValidity() && input.value.trim())) return;
    const [gamma,...gain] = inputs.map(input => Number(input.value));
    Object.assign(config,{gamma,gain});
    sendConfig(true,selected,"calibration-notice");
  };
  byId("dnd").onchange = () => requestAction("dnd");
}

byId("color").oninput = event => edit({rgb:event.target.value.toUpperCase()});
byId("hex").oninput = event => {
  const value = event.target.value.replace(/^#/,"");
  if (/^[0-9a-fA-F]{6}$/.test(value)) edit({rgb:"#"+value.toUpperCase()},false);
};
for (const id of ["red","green","blue"]) byId(id).oninput = () =>
  edit({rgb:"#"+["red","green","blue"].map(channel => Number(byId(channel).value).toString(16).padStart(2,"0").toUpperCase()).join("")});
byId("period").oninput = event => edit({period_ms:Number(event.target.value)});
byId("brightness").oninput = event => edit({brightness:Number(event.target.value)});
byId("press-choice").onchange = event => edit({press:event.target.value});
byId("reset").onclick = () => {
  if (defaults) edit({...defaults.states[selected]});
};
byId("flash").onclick = () => sendConfig(false,selected);
byId("save").onclick = () => sendConfig(true);
byId("close-picker").onclick = () => byId("picker").close();
byId("settings").onclick = () => moveTo("lights");
byId("connect").onclick = () => moveTo("agents");
byId("back").onclick = byId("window-dashboard").onclick = () => moveTo("dashboard");
for (const button of byId("nav").querySelectorAll("button")) button.onclick = () => moveTo(button.dataset.page);

Promise.all([request("lights"),request("defaults")]).then(([stored,initial]) => {
  config = stored; defaults = initial;
  initControls();
  if (new URLSearchParams(location.search).get("page") === "lights") moveTo("lights");
  refresh();
  setInterval(refresh,900);
}).catch(error => {
  byId("status").textContent = "Helper unavailable";
  byId("description").textContent = error.message;
});
