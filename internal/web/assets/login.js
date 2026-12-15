(function () {
	"use strict";

	var root = document.documentElement;
	var errorKey = "";

	function $(selector) {
		return document.querySelector(selector);
	}

	function tr(key) {
		return window.terminaxI18n.conv(key);
	}

	function showError(key, message) {
		errorKey = key || "";
		var box = $("#login-error");
		if (!box) {
			return;
		}
		var text = message || (key ? tr(key) : "");
		box.textContent = text;
		box.hidden = !text;
	}

	function submit(event) {
		event.preventDefault();
		var form = event.target;
		var username = form.querySelector('[name="username"]').value.trim();
		var password = form.querySelector('[name="password"]').value;
		var button = $("#login-submit");
		showError("");
		if (button) {
			button.disabled = true;
			button.textContent = tr("ui.signing_in");
		}
		fetch("/api/login", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			credentials: "same-origin",
			body: JSON.stringify({ username: username, password: password })
		}).then(function (response) {
			if (response.ok) {
				var hash = window.location.hash && window.location.hash.indexOf("#/") === 0 ? window.location.hash : "";
				window.location.replace("/" + hash);
				return;
			}
			return response.json().catch(function () {
				return {};
			}).then(function (data) {
				if (response.status === 401) {
					throw { messageKey: "ui.login_failed" };
				}
				if (response.status === 429) {
					throw { messageKey: "ui.login_rate_limited" };
				}
				throw new Error(data.error || response.statusText);
			});
		}).catch(function (error) {
			if (error && error.messageKey) {
				showError(error.messageKey);
			} else {
				showError("", error && error.message ? error.message : tr("ui.login_failed"));
			}
			if (button) {
				button.disabled = false;
				button.textContent = tr("ui.login");
			}
			var pass = $("#login-password");
			if (pass) {
				pass.focus();
				pass.select();
			}
		});
	}

	function syncPasswordToggle() {
		var input = $("#login-password");
		var toggle = $("#password-toggle");
		if (!input || !toggle) {
			return;
		}
		var revealed = input.type === "text";
		var key = revealed ? "ui.hide_password" : "ui.show_password";
		toggle.classList.toggle("revealed", revealed);
		toggle.setAttribute("aria-pressed", revealed ? "true" : "false");
		toggle.title = tr(key);
		toggle.setAttribute("aria-label", tr(key));
	}

	document.addEventListener("DOMContentLoaded", function () {
		root.classList.add("app-ready");
		var form = $("#login-form");
		if (form) {
			form.addEventListener("submit", submit);
		}
		var input = $("#login-password");
		var toggle = $("#password-toggle");
		if (input && toggle) {
			toggle.addEventListener("click", function () {
				input.type = input.type === "password" ? "text" : "password";
				syncPasswordToggle();
				input.focus();
			});
		}
		syncPasswordToggle();
		var submitButton = $("#login-submit");
		if (submitButton) {
			submitButton.textContent = tr("ui.login");
		}
		var username = $("#login-username");
		if (username) {
			username.focus();
		}
		document.addEventListener("terminax:lang", function () {
			if (errorKey) {
				showError(errorKey);
			}
			var button = $("#login-submit");
			if (button && !button.disabled) {
				button.textContent = tr("ui.login");
			}
			syncPasswordToggle();
		});
	});
})();
