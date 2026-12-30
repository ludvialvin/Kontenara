// Kontenara v2 client features: streaming, refine, jobs polling, users,
// assets, 2FA, password, SEO suggestions and clipboard helpers.
(function () {
  "use strict";
  var I18N = window.CG_I18N || {};
  function t(key, fallback) { return I18N[key] || fallback || key; }
  function byId(id) { return document.getElementById(id); }

  function req(url, method, body) {
    return fetch(url, {
      method: method,
      headers: { "Content-Type": "application/json" },
      credentials: "same-origin",
      body: body ? JSON.stringify(body) : null
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) { throw new Error(data.error || ("HTTP " + resp.status)); }
        return data;
      });
    });
  }
  function csrf() {
    var el = document.querySelector("input[name=csrf]");
    return el ? el.value : "";
  }
  function toast(msg, type) { if (window.toast) window.toast(msg, type); }

  // ------------------------------------------------ clipboard
  function copyText(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text);
    }
    var ta = document.createElement("textarea");
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); } catch (e) {}
    ta.remove();
    return Promise.resolve();
  }

  // ------------------------------------------------ streaming generate
  function streamForm(form) {
    var panel = byId("stream-panel");
    var out = byId("stream-output");
    var count = byId("stream-count");
    if (!panel || !out) { form.submit(); return; }
    var fd = new FormData(form);
    var params = new URLSearchParams();
    params.set("csrf", csrf());
    params.set("prompt", fd.get("prompt") || "");
    ["title", "format", "tone", "lang", "template", "provider_id", "tags", "folder"].forEach(function (k) {
      if (fd.get(k)) { params.set(k, fd.get(k)); }
    });
    params.set("save", "0");

    panel.classList.remove("hidden");
    out.textContent = "";
    if (count) count.textContent = "0";

    var es = new EventSource("/api/generate/stream?" + params.toString());
    var acc = "";
    es.addEventListener("delta", function (ev) {
      try {
        var d = JSON.parse(ev.data);
        acc += d.text || "";
        out.textContent = acc;
        out.scrollTop = out.scrollHeight;
        if (count) count.textContent = String(acc.split(/\s+/).filter(Boolean).length);
      } catch (e) {}
    });
    es.addEventListener("error", function (ev) {
      if (ev && ev.data) {
        try { toast(JSON.parse(ev.data).error || t("common.failed"), "error"); } catch (e) { toast(t("common.failed"), "error"); }
      }
      es.close();
    });
    es.addEventListener("done", function (ev) {
      es.close();
      try {
        var d = JSON.parse(ev.data);
        if (d.saved && d.id) { window.location.href = "/content/" + d.id; }
      } catch (e) {}
    });
    es.onerror = function () { es.close(); };

    var saveBtn = byId("stream-save");
    if (saveBtn) {
      saveBtn.onclick = function () {
        if (!acc.trim()) { toast(t("content.error", "Nothing to save"), "error"); return; }
        req("/api/generate/content", "POST", {
          title: fd.get("title") || "", prompt: fd.get("prompt") || "",
          format: fd.get("format") || "", language: fd.get("lang") || "en",
          tone: fd.get("tone") || "", template: fd.get("template") || "",
          provider_id: parseInt(fd.get("provider_id") || "0", 10),
          tags: (fd.get("tags") || "").split(",").map(function (s) { return s.trim(); }).filter(Boolean),
          folder: fd.get("folder") || ""
        }).then(function (c) { window.location.href = "/content/" + c.id; })
          .catch(function (err) { toast(err.message, "error"); });
      };
    }
    var copyBtn = byId("stream-copy");
    if (copyBtn) {
      copyBtn.onclick = function () { copyText(acc).then(function () { toast(t("common.copied")); }); };
    }
  }

  // ------------------------------------------------ jobs polling
  function statusLabel(s) {
    return t("job." + s, s);
  }
  function pollJobs() {
    var list = byId("jobs-list");
    if (!list) { return; }
    var ids = [];
    list.querySelectorAll("[data-job-id]").forEach(function (el) { ids.push(el.getAttribute("data-job-id")); });
    fetch("/api/jobs", { credentials: "same-origin" })
      .then(function (r) { return r.json(); })
      .then(function (data) {
        (data.items || []).forEach(function (job) {
          var el = list.querySelector('[data-job-id="' + job.id + '"]');
          if (!el) { return; }
          var badge = el.querySelector("[data-job-badge]");
          if (badge) badge.textContent = statusLabel(job.status);
          var bar = el.querySelector("[data-job-bar]");
          if (bar) bar.style.width = Math.max(0, Math.min(100, job.progress || 0)) + "%";
          var pct = el.querySelector("[data-job-pct]");
          if (pct) pct.textContent = (job.progress || 0) + "%";
          el.setAttribute("data-job-status", job.status);
          if (job.status === "succeeded" || job.status === "failed") {
            // Refresh once when a job reaches a terminal state.
            if (!el.getAttribute("data-finalized")) {
              el.setAttribute("data-finalized", "1");
              setTimeout(function () { if (job.status === "succeeded") window.location.reload(); }, 900);
            }
          }
        });
      }).catch(function () {});
  }
  var pollTimer = setInterval(pollJobs, 2500);
  window.addEventListener("beforeunload", function () { clearInterval(pollTimer); });

  // ------------------------------------------------ reference image upload
  function uploadRefImage(input) {
    var file = input.files && input.files[0];
    if (!file) return;
    var fd = new FormData();
    fd.append("image", file);
    fetch("/api/uploads/image", {
      method: "POST", credentials: "same-origin",
      headers: { "X-CSRF-Token": csrf() }, body: fd
    }).then(function (r) { return r.json().then(function (d) { if (!r.ok) throw new Error(d.error || "upload"); return d; }); })
      .then(function (d) {
        if (byId("reference_image")) byId("reference_image").value = d.path;
        var prev = byId("ref-preview");
        var img = byId("ref-img");
        if (prev && img) {
          img.src = URL.createObjectURL(file);
          prev.classList.remove("hidden");
        }
        toast(t("video.uploaded"));
      })
      .catch(function (err) { toast(t("video.upload_failed") + ": " + err.message, "error"); });
  }

  // ------------------------------------------------ user modal
  function openUserModal(mode, btn) {
    var modal = byId("user-modal");
    var form = byId("user-form");
    if (!modal || !form) return;
    form.reset();
    byId("uf-id").value = "";
    byId("uf-enabled").checked = true;
    byId("uf-quota").value = "0";
    byId("user-modal-title").textContent = form.getAttribute("data-create-title");
    byId("uf-username").disabled = false;
    var hint = byId("uf-pw-hint");
    if (hint) hint.textContent = "";
    if (mode === "edit" && btn) {
      byId("uf-id").value = btn.getAttribute("data-id") || "";
      byId("uf-username").value = btn.getAttribute("data-username") || "";
      byId("uf-username").disabled = true;
      byId("uf-role").value = btn.getAttribute("data-role") || "editor";
      byId("uf-enabled").checked = btn.getAttribute("data-enabled") === "true";
      byId("uf-quota").value = btn.getAttribute("data-quota") || "0";
      byId("user-modal-title").textContent = form.getAttribute("data-edit-title");
      if (hint) hint.textContent = "— " + t("users.reset_password", "leave blank to keep");
    }
    modal.classList.remove("hidden");
    modal.classList.add("flex");
  }
  function closeUserModal() {
    var m = byId("user-modal");
    if (m) { m.classList.add("hidden"); m.classList.remove("flex"); }
  }
  function submitUser(ev) {
    ev.preventDefault();
    var id = byId("uf-id").value;
    var payload = {
      username: byId("uf-username").value,
      password: byId("uf-password").value,
      role: byId("uf-role").value,
      enabled: byId("uf-enabled").checked,
      quota_calls: parseInt(byId("uf-quota").value || "0", 10)
    };
    if (!id) { delete payload.role; payload.role = byId("uf-role").value; }
    req(id ? "/api/users/" + id : "/api/users", id ? "PUT" : "POST", payload)
      .then(function () { window.location.reload(); })
      .catch(function (err) { toast(err.message, "error"); });
  }

  // ------------------------------------------------ asset modal
  function openAssetModal(btn) {
    var modal = byId("asset-modal");
    if (!modal) return;
    byId("am-id").value = btn.getAttribute("data-id") || "";
    byId("am-title").value = btn.getAttribute("data-title") || "";
    byId("am-tags").value = btn.getAttribute("data-tags") || "";
    byId("am-folder").value = btn.getAttribute("data-folder") || "";
    modal.classList.remove("hidden");
    modal.classList.add("flex");
  }
  function closeAssetModal() {
    var m = byId("asset-modal");
    if (m) { m.classList.add("hidden"); m.classList.remove("flex"); }
  }
  function submitAsset(ev) {
    ev.preventDefault();
    var id = byId("am-id").value;
    req("/api/assets/" + id, "PUT", {
      title: byId("am-title").value,
      tags: byId("am-tags").value.split(",").map(function (s) { return s.trim(); }).filter(Boolean),
      folder: byId("am-folder").value
    }).then(function () { window.location.reload(); })
      .catch(function (err) { toast(err.message, "error"); });
  }

  // ------------------------------------------------ password & 2FA
  function submitPassword(ev) {
    ev.preventDefault();
    var a = byId("new_password").value, b = byId("new_password2").value;
    if (a !== b) { toast(t("auth.confirm_password") + " ≠", "error"); return; }
    req("/api/account/password", "POST", {
      current_password: byId("current_password").value,
      new_password: a
    }).then(function (d) {
      toast(t("account.password_changed"));
      if (d.csrf) {
        document.querySelectorAll("input[name=csrf]").forEach(function (el) { el.value = d.csrf; });
        // Refreshing picks up a new session CSRF cookie for future requests.
        setTimeout(function () { window.location.reload(); }, 600);
      }
    }).catch(function (err) { toast(err.message, "error"); });
  }
  function setup2FA() {
    req("/api/account/2fa/setup", "POST", {}).then(function (d) {
      var box = byId("twofa-setup");
      if (box) box.classList.remove("hidden");
      if (byId("twofa-setup-btn")) byId("twofa-setup-btn").classList.add("hidden");
      if (byId("twofa-secret")) byId("twofa-secret").textContent = d.secret;
      if (byId("twofa-uri")) byId("twofa-uri").href = d.otpauth_url;
      toast(t("account.2fa_setup_done"));
    }).catch(function (err) { toast(err.message, "error"); });
  }
  function enable2FA() {
    req("/api/account/2fa/enable", "POST", { code: byId("tfa-enable-code").value })
      .then(function () { toast(t("account.2fa_enabled")); setTimeout(function () { window.location.reload(); }, 600); })
      .catch(function () { toast(t("account.2fa_invalid"), "error"); });
  }
  function disable2FA(ev) {
    ev.preventDefault();
    req("/api/account/2fa/disable", "POST", { password: byId("tfa-pass").value, code: byId("tfa-code").value })
      .then(function () { toast(t("account.2fa_disabled")); setTimeout(function () { window.location.reload(); }, 600); })
      .catch(function () { toast(t("account.2fa_invalid"), "error"); });
  }

  // ------------------------------------------------ content refine & SEO
  function submitRefine(ev) {
    ev.preventDefault();
    var form = ev.target;
    var id = form.getAttribute("data-content-id");
    var btn = form.querySelector("button[type=submit]");
    var original = btn ? btn.innerHTML : "";
    if (btn) { btn.disabled = true; btn.innerHTML = t("content.refine_running", "Refining..."); }
    req("/api/contents/" + id + "/refine", "POST", {
      instruction: byId("refine-instruction").value,
      provider_id: parseInt(byId("refine-provider").value || "0", 10),
      language: byId("refine-lang").value
    }).then(function () { window.location.reload(); })
      .catch(function (err) {
        toast(err.message, "error");
        if (btn) { btn.disabled = false; btn.innerHTML = original; }
      });
  }
  function suggestSEO(id) {
    req("/api/contents/" + id + "/seo", "POST", {}).then(function (d) {
      var mt = byId("meta_title"), md = byId("meta_description"), kw = byId("keywords");
      if (mt) mt.value = d.meta_title || "";
      if (md) md.value = d.meta_description || "";
      if (kw) kw.value = (d.keywords || []).join(", ");
      toast(t("content.saved"));
    }).catch(function (err) { toast(err.message, "error"); });
  }

  // ------------------------------------------------ schedules
  function submitSchedule(ev) {
    ev.preventDefault();
    req("/api/schedules", "POST", {
      content_id: parseInt(byId("sc-content").value || "0", 10),
      target_url: byId("sc-url").value,
      scheduled_at: byId("sc-at").value,
      auth_bearer: byId("sc-bearer") ? byId("sc-bearer").value : "",
      headers: byId("sc-headers") ? byId("sc-headers").value : ""
    }).then(function () {
      toast(t("schedules.created"));
      setTimeout(function () { window.location.reload(); }, 500);
    }).catch(function (err) { toast(err.message, "error"); });
  }

  // ------------------------------------------------ template field sync
  function onTemplateChange(sel) {
    var opt = sel.options[sel.selectedIndex];
    if (!opt) return;
    var f = opt.getAttribute("data-format"), to = opt.getAttribute("data-tone");
    if (f && byId("format")) byId("format").value = f;
    if (to && byId("tone")) byId("tone").value = to;
  }

  // ------------------------------------------------ event wiring
  document.addEventListener("click", function (ev) {
    var el = ev.target.closest("[data-action]");
    if (!el) return;
    var action = el.getAttribute("data-action");
    switch (action) {
      case "open-user-modal":
        openUserModal(el.getAttribute("data-mode") || "create", el);
        break;
      case "close-user-modal":
        closeUserModal();
        break;
      case "edit-asset":
        openAssetModal(el);
        break;
      case "close-asset-modal":
        closeAssetModal();
        break;
      case "retry-job":
        req("/api/jobs/" + el.getAttribute("data-id") + "/retry", "POST", {})
          .then(function () { window.location.reload(); })
          .catch(function (err) { toast(err.message, "error"); });
        break;
      case "refresh-jobs":
        window.location.reload();
        break;
      case "copy-content":
        (function () {
          var target = byId(el.getAttribute("data-target"));
          var text = target ? (target.innerText || target.textContent || "") : "";
          copyText(text).then(function () { toast(t("common.copied")); });
        })();
        break;
      case "suggest-seo":
        suggestSEO(el.getAttribute("data-id"));
        break;
      case "clear-ref-image":
        if (byId("reference_image")) byId("reference_image").value = "";
        var prev = byId("ref-preview");
        if (prev) prev.classList.add("hidden");
        break;
    }
  });

  document.addEventListener("submit", function (ev) {
    var f = ev.target;
    if (!f) return;
    if (f.id === "user-form") { submitUser(ev); return; }
    if (f.id === "asset-form") { submitAsset(ev); return; }
    if (f.id === "password-form") { submitPassword(ev); return; }
    if (f.id === "refine-form") { submitRefine(ev); return; }
    if (f.id === "schedule-form") { submitSchedule(ev); return; }
    if (f.id === "twofa-disable-form") { disable2FA(ev); return; }
    if (f.id === "content-form" && byId("stream-toggle") && byId("stream-toggle").checked) {
      if (ev.preventDefault) ev.preventDefault();
      streamForm(f);
      return;
    }
  });

  document.addEventListener("change", function (ev) {
    if (ev.target.id === "template") { onTemplateChange(ev.target); }
    if (ev.target.id === "ref-image") { uploadRefImage(ev.target); }
  });

  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("#twofa-setup-btn, #twofa-enable-btn");
    if (!btn) return;
    if (btn.id === "twofa-setup-btn") setup2FA();
    else enable2FA();
  });

  document.addEventListener("click", function (ev) {
    if (ev.target && ev.target.id === "user-modal") closeUserModal();
    if (ev.target && ev.target.id === "asset-modal") closeAssetModal();
  });
})();
