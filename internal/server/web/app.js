// 開発環境ポータルの画面。ポータルの API(/api/environments)だけを使う。
"use strict";

const services = ["application", "status", "notification", "portal"];
const tbody = document.getElementById("environments");
const form = document.getElementById("create-form");
const formMessage = document.getElementById("form-message");

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) {
    const data = await res.json().catch(() => ({}));
    throw new Error(data.error || `HTTP ${res.status}`);
  }
  return res.status === 202 ? null : res.json();
}

// 要素を作る。children は文字列か要素
function el(tag, attrs, ...children) {
  const e = document.createElement(tag);
  Object.entries(attrs || {}).forEach(([k, v]) => e.setAttribute(k, v));
  children.forEach((c) => e.append(c));
  return e;
}

function render(envs) {
  tbody.replaceChildren();
  if (envs.length === 0) {
    tbody.append(el("tr", {}, el("td", { colspan: "5" }, "環境はまだありません")));
    return;
  }
  for (const env of envs) {
    const status = env.status || {};
    const state = el("td", {},
      el("span", { class: status.ready ? "ready" : "pending" }, status.ready ? "使える" : "準備中"));
    if (status.message) state.append(el("span", { class: "message" }, status.message));

    const app = el("td", {});
    if (!env.app.enabled) {
      app.append("なし");
    } else if (status.url) {
      app.append(el("a", { href: status.url, target: "_blank", rel: "noopener" }, status.url));
      if (status.chartVersion) app.append(el("span", { class: "message" }, `chart ${status.chartVersion}`));
    }
    const tags = Object.entries(env.app.tags || {}).map(([s, t]) => `${s}: ${t}`).join(", ");
    if (tags) app.append(el("span", { class: "message" }, tags));

    const connect = el("td", {}, status.connectCommand ? el("code", {}, status.connectCommand) : "");

    const del = el("button", { class: "danger", type: "button" }, "消す");
    del.disabled = !!status.deleting;
    del.addEventListener("click", async () => {
      if (!confirm(`環境 ${env.name} を消します。中のアプリとデータもすべて消えます。よろしいですか?`)) return;
      try {
        await api("DELETE", `/api/environments/${encodeURIComponent(env.name)}`);
        refresh();
      } catch (e) {
        alert(e.message);
      }
    });

    tbody.append(el("tr", {}, el("td", {}, env.name), state, app, connect, el("td", {}, del)));
  }
}

async function refresh() {
  try {
    render(await api("GET", "/api/environments"));
  } catch (e) {
    tbody.replaceChildren(el("tr", {}, el("td", { colspan: "5" }, `一覧を取得できません: ${e.message}`)));
  }
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const data = new FormData(form);
  const body = { name: data.get("name"), app: { enabled: data.get("appEnabled") === "on" } };
  if (body.app.enabled) {
    const chartVersion = data.get("chartVersion").trim();
    if (chartVersion) body.app.chartVersion = chartVersion;
    const tags = {};
    services.forEach((s) => {
      const tag = data.get(`tag-${s}`).trim();
      if (tag) tags[s] = tag;
    });
    if (Object.keys(tags).length > 0) body.app.tags = tags;
  }
  formMessage.className = "";
  formMessage.textContent = "作成を依頼しています…";
  try {
    await api("POST", "/api/environments", body);
    formMessage.textContent = `環境 ${body.name} の作成を始めました。`;
    form.reset();
    refresh();
  } catch (e) {
    formMessage.className = "error";
    formMessage.textContent = e.message;
  }
});

refresh();
setInterval(refresh, 5000);
