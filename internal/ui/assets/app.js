// Kontenara client-side helpers: theme, language, provider modal, async actions.
(function () {
  "use strict";

  var I18N = window.CG_I18N || {};
  function t(key, fallback) { return I18N[key] || fallback || key; }

  // ------------------------------------------------------------ theme
  var themePref = function () { return document.documentElement.getAttribute("data-theme-pref") || "system"; };
  function applyTheme(pref) {
    var dark = pref === "dark" || (pref === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches);
    document.documentElement.setAttribute("data-theme", dark ? "dark" : "light");
    document.documentElement.setAttribute("data-theme-pref", pref);
    document.documentElement.classList.toggle("dark", dark);
    document.documentElement.style.colorScheme = dark ? "dark" : "light";
    document.cookie = "cg_theme=" + pref + "; path=/; max-age=31536000; SameSite=Lax";
    updateThemeChecks(pref);
  }
  function updateThemeChecks(pref) {
    document.querySelectorAll("[data-check]").forEach(function (el) {
      el.textContent = el.getAttribute("data-check") === pref ? "✓" : "·";
    });
    document.querySelectorAll("[data-theme-cards] [data-action='set-theme']").forEach(function (el) {
      var active = el.getAttribute("data-theme") === pref;
      el.classList.toggle("border-cyan-400", active);
      el.classList.toggle("bg-cyan-50/50", active);
      el.classList.toggle("dark:border-cyan-500/50", active);
      el.classList.toggle("dark:bg-cyan-500/10", active);
    });
  }
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", function () {
    if (themePref() === "system") applyTheme("system");
  });

  window.closeMenus = function () {
    document.querySelectorAll("[data-theme-panel],[data-lang-panel]").forEach(function (el) { el.classList.add("hidden"); });
  };

  // ------------------------------------------------------------ toasts
  function toast(message, type) {
    var root = document.getElementById("toasts");
    if (!root) { return; }
    var el = document.createElement("div");
    el.className = "pointer-events-auto rounded-xl border px-4 py-3 text-sm shadow-lg transition-all " +
      (type === "error"
        ? "border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-500/30 dark:bg-rose-950/80 dark:text-rose-200"
        : "border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-950/80 dark:text-emerald-200");
    el.textContent = message;
    root.appendChild(el);
    setTimeout(function () { el.remove(); }, 4200);
  }
  window.toast = toast;

  // ------------------------------------------------------------ http helpers
  function request(url, method, body) {
    return fetch(url, {
      method: method,
      headers: { "Content-Type": "application/json" },
      credentials: "same-origin",
      body: body ? JSON.stringify(body) : null
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (resp.status === 401) { window.location.href = "/login"; }
        if (!resp.ok) { throw new Error(data.error || ("HTTP " + resp.status)); }
        return data;
      });
    });
  }

  // ------------------------------------------------------------ confirm modal
  var pendingConfirm = null;
  function openConfirm(message, onYes) {
    var root = document.getElementById("confirm-root");
    if (!root) { return; }
    document.getElementById("confirm-message").textContent = message;
    root.classList.remove("hidden");
    root.classList.add("flex");
    pendingConfirm = onYes;
  }
  function closeConfirm() {
    var root = document.getElementById("confirm-root");
    if (root) { root.classList.add("hidden"); root.classList.remove("flex"); }
    pendingConfirm = null;
  }

  // ------------------------------------------------------------ provider modal
  var presets = [];
  try {
    var presetEl = document.getElementById("provider-presets");
    if (presetEl) { presets = JSON.parse(presetEl.textContent || "[]"); }
  } catch (e) {}

  function byId(id) { return document.getElementById(id); }
  function openProviderModal(mode, btn) {
    var root = byId("provider-modal");
    if (!root) { return; }
    var form = byId("provider-form");
    form.reset();
    byId("pf-id").value = "";
    byId("pf-enabled").checked = true;
    byId("pf-clear-wrap").style.display = "none";
    byId("pf-key").placeholder = "sk-...";
    byId("provider-modal-title").textContent = mode === "edit" ? form.getAttribute("data-edit-title") : form.getAttribute("data-create-title");
    if (mode === "edit" && btn) {
      byId("pf-id").value = btn.getAttribute("data-id") || "";
      byId("pf-name").value = btn.getAttribute("data-name") || "";
      byId("pf-kind").value = btn.getAttribute("data-kind") || "text";
      byId("pf-mode").value = btn.getAttribute("data-mode-value") || "cloud";
      byId("pf-url").value = btn.getAttribute("data-url") || "";
      byId("pf-model").value = btn.getAttribute("data-model") || "";
      byId("pf-enabled").checked = (btn.getAttribute("data-enabled") === "true");
      var pricesRaw = btn.getAttribute("data-prices") || "";
      if (pricesRaw && pricesRaw !== "{}" && byId("pf-prices")) {
        try { byId("pf-prices").value = JSON.stringify(JSON.parse(pricesRaw)); } catch (e) { byId("pf-prices").value = ""; }
      }
      if (byId("pf-timeout")) byId("pf-timeout").value = btn.getAttribute("data-timeout") || "120";
      if (byId("pf-retries")) byId("pf-retries").value = btn.getAttribute("data-retries") || "0";
      var hasKey = btn.getAttribute("data-has-key") === "true";
      byId("pf-clear-wrap").style.display = hasKey ? "flex" : "none";
      if (hasKey) { byId("pf-key").placeholder = "•••• " + (btn.getAttribute("data-hint") || ""); }
      byId("provider-modal-title").textContent = form.getAttribute("data-edit-title");
    } else if (mode === "create") {
      byId("provider-modal-title").textContent = form.getAttribute("data-create-title");
    }
    root.classList.remove("hidden");
    root.classList.add("flex");
  }
  function closeProviderModal() {
    var root = byId("provider-modal");
    if (root) { root.classList.add("hidden"); root.classList.remove("flex"); }
  }
  function applyPreset(key) {
    var preset = presets.filter(function (p) { return p.key === key; })[0];
    if (!preset) { return; }
    byId("pf-name").value = preset.name;
    byId("pf-kind").value = preset.kind === "multi" ? "text" : preset.kind;
    byId("pf-mode").value = preset.mode;
    byId("pf-url").value = preset.base_url;
    byId("pf-model").value = preset.model || "";
    byId("pf-key").required = !!preset.needs_key && !byId("pf-id").value;
  }

  function providerPayload(form) {
    var fd = new FormData(form);
    var prices = {};
    var raw = (byId("pf-prices") && byId("pf-prices").value || "").trim();
    if (raw) {
      try { prices = JSON.parse(raw); } catch (e) { throw new Error("Harga model bukan JSON yang valid"); }
    }
    return {
      name: fd.get("name"),
      kind: fd.get("kind"),
      mode: fd.get("mode"),
      base_url: fd.get("base_url"),
      model: fd.get("model"),
      api_key: fd.get("api_key") || "",
      clear_key: fd.get("clear_key") === "1",
      extra_kinds: fd.get("extra_kinds") || "",
      prices: prices,
      timeout_seconds: parseInt(fd.get("timeout_seconds") || "120", 10),
      max_retries: parseInt(fd.get("max_retries") || "0", 10),
      poll_interval_ms: parseInt(fd.get("poll_interval_ms") || "0", 10),
      enabled: byId("pf-enabled").checked
    };
  }

  function submitProvider(ev) {
    ev.preventDefault();
    var id = byId("pf-id").value;
    var payload = providerPayload(ev.target);
    var url = "/api/providers" + (id ? "/" + id : "");
    var method = id ? "PUT" : "POST";
    request(url, method, payload).then(function () {
      window.location.href = "/providers";
    }).catch(function (err) {
      toast(err.message || t("common.failed"), "error");
    });
  }

  // ------------------------------------------------------------ actions
  document.addEventListener("click", function (ev) {
    var el = ev.target.closest("[data-action]");
    if (!el) return;
    var action = el.getAttribute("data-action");
    switch (action) {
      case "toggle-sidebar":
        var sb = document.getElementById("sidebar");
        if (sb) { sb.classList.toggle("hidden"); sb.classList.toggle("flex"); }
        break;
      case "toggle-theme-menu":
        var tp = document.querySelector("[data-theme-panel]");
        var lp = document.querySelector("[data-lang-panel]");
        if (lp) lp.classList.add("hidden");
        if (tp) tp.classList.toggle("hidden");
        break;
      case "toggle-lang-menu":
        var tp2 = document.querySelector("[data-theme-panel]");
        var lp2 = document.querySelector("[data-lang-panel]");
        if (tp2) tp2.classList.add("hidden");
        if (lp2) lp2.classList.toggle("hidden");
        break;
      case "set-theme":
        applyTheme(el.getAttribute("data-theme") || "system");
        window.closeMenus();
        break;
      case "open-provider-modal":
        openProviderModal(el.getAttribute("data-mode") || "create", el);
        break;
      case "close-provider-modal":
        closeProviderModal();
        break;
      case "confirm-no":
        closeConfirm();
        break;
      case "confirm-yes":
        var fn = pendingConfirm;
        closeConfirm();
        if (fn) fn();
        break;
      case "delete-item":
        (function () {
          var url = el.getAttribute("data-url");
          var message = el.getAttribute("data-confirm") || t("common.failed");
          var redirect = el.getAttribute("data-redirect");
          openConfirm(message, function () {
            request(url, "DELETE").then(function () {
              if (redirect) { window.location.href = redirect; } else { window.location.reload(); }
            }).catch(function (err) { toast(err.message || t("common.failed"), "error"); });
          });
        })();
        break;
      case "toggle-provider":
        (function () {
          var id = el.getAttribute("data-id");
          var next = el.getAttribute("data-enabled") !== "true";
          el.setAttribute("data-loading", "true");
          request("/api/providers/" + id + "/toggle", "POST", { enabled: next }).then(function () {
            window.location.reload();
          }).catch(function (err) { toast(err.message || t("common.failed"), "error"); });
        })();
        break;
      case "test-provider":
        (function () {
          var id = el.getAttribute("data-id");
          var original = el.textContent;
          el.textContent = t("providers.testing", "Testing...");
          el.disabled = true;
          request("/api/providers/" + id + "/test", "POST", {}).then(function () {
            toast(t("providers.test_ok", "Connection successful"), "success");
          }).catch(function (err) {
            toast(String(t("providers.test_fail", "Connection failed: %s")).replace("%s", err.message), "error");
          }).finally(function () { el.textContent = original; el.disabled = false; });
        })();
        break;
    }
  });

  document.addEventListener("change", function (ev) {
    if (ev.target && ev.target.id === "pf-preset") { applyPreset(ev.target.value); }
  });
  document.addEventListener("submit", function (ev) {
    var form = ev.target;
    if (form && form.id === "provider-form") { submitProvider(ev); return; }
    if (form && form.hasAttribute("data-loading-form")) {
      var btn = form.querySelector("button[type=submit]");
      if (btn) {
        var label = btn.getAttribute("data-loading-text");
        if (label) {
          btn.disabled = true;
          var original = btn.innerHTML;
          btn.innerHTML = label;
          // restore if request is cancelled
          window.addEventListener("pageshow", function () { btn.disabled = false; btn.innerHTML = original; });
        }
      }
    }
  });
  document.addEventListener("click", function (ev) {
    if (ev.target && ev.target.id === "confirm-root") closeConfirm();
    if (ev.target && ev.target.id === "provider-modal") closeProviderModal();
    if (ev.target && ev.target.id === "modal-root") { ev.target.classList.add("hidden"); ev.target.classList.remove("flex"); }
  });
  document.addEventListener("click", function (ev) {
    if (!ev.target.closest("[data-theme-menu]") && !ev.target.closest("[data-lang-menu]")) window.closeMenus();
  });
})();
