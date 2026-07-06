// NodeHive dashboard — the "minimal JS" of §2.8. No framework, no SPA.
// Behaviors are declared with data-* attributes so the strict CSP ('self',
// no inline) holds. Mutations go to the existing /v1 JSON API (same origin,
// session cookie) so FSM/validation logic stays single-sourced server-side.
"use strict";

function showError(form, message) {
  var el = form.querySelector(".form-error");
  if (el) el.textContent = message;
}

// data-api-form: submit -> fetch JSON to form.action.
//   data-method     HTTP method (default POST)
//   data-int        comma list of fields to send as integers
//   data-redirect   location on success; {id} replaced from the response
//   data-token-field  response field revealed once into #token-reveal
document.addEventListener("submit", function (ev) {
  var form = ev.target;
  if (!form.hasAttribute("data-api-form")) return;
  ev.preventDefault();
  var body = {};
  var ints = (form.getAttribute("data-int") || "").split(",");
  new FormData(form).forEach(function (v, k) {
    if (k.slice(0, 1) === "_") return; // presentation-only fields (e.g. confirm boxes)
    body[k] = ints.indexOf(k) >= 0 ? parseInt(v, 10) : v;
  });
  var btn = form.querySelector("[type=submit]");
  if (btn) btn.disabled = true;
  fetch(form.action, {
    method: form.getAttribute("data-method") || "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  })
    .then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) {
          var msg = (data.error && data.error.message) || "request failed (" + resp.status + ")";
          showError(form, msg);
          if (btn) btn.disabled = false;
          return;
        }
        var tokenField = form.getAttribute("data-token-field");
        if (tokenField) {
          var reveal = document.getElementById("token-reveal");
          if (reveal) {
            reveal.querySelector("code").textContent = data[tokenField] || "";
            reveal.hidden = false;
          }
          form.reset();
          if (btn) btn.disabled = false;
          return;
        }
        var to = form.getAttribute("data-redirect") || window.location.pathname;
        window.location.assign(to.replace("{id}", data.id || ""));
      });
    })
    .catch(function () {
      showError(form, "network error — please retry");
      if (btn) btn.disabled = false;
    });
});

// data-confirm-input / data-confirm-expected: typed-confirm gate (delete).
document.addEventListener("input", function (ev) {
  var input = ev.target;
  if (!input.hasAttribute("data-confirm-input")) return;
  var form = input.form;
  var btn = form && form.querySelector("[type=submit]");
  if (btn) btn.disabled = input.value !== input.getAttribute("data-confirm-expected");
});

// data-copy: copy the text of the element referenced by the selector.
document.addEventListener("click", function (ev) {
  var el = ev.target.closest("[data-copy]");
  if (!el) return;
  ev.preventDefault();
  var src = document.querySelector(el.getAttribute("data-copy"));
  if (!src) return;
  navigator.clipboard.writeText(src.textContent.trim()).then(function () {
    var old = el.textContent;
    el.textContent = "copied";
    setTimeout(function () { el.textContent = old; }, 1200);
  });
});

// data-logout: POST /v1/auth/logout then land on /signin.
document.addEventListener("click", function (ev) {
  var el = ev.target.closest("[data-logout]");
  if (!el) return;
  ev.preventDefault();
  fetch("/v1/auth/logout", { method: "POST" }).finally(function () {
    window.location.assign("/signin");
  });
});

// data-poll on <body>: reload every N seconds while the tab is visible
// (5 s transitional states / 60 s RUNNING, §2.8).
(function () {
  var secs = parseInt(document.body.getAttribute("data-poll") || "0", 10);
  if (!secs) return;
  setInterval(function () {
    if (document.visibilityState === "visible") window.location.reload();
  }, secs * 1000);
})();
