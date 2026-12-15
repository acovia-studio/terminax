(function () {
	"use strict";

	var root = document.documentElement;
	var instanceDialog = document.getElementById("instance-dialog");
	var deleteDialog = document.getElementById("delete-dialog");
	var logoutDialog = document.getElementById("logout-dialog");
	var state = {
		instances: [],
		version: "",
		dataDir: "",
		username: "",
		selected: "",
		view: "home",
		editing: "",
		deleting: "",
		events: null,
		loaded: false,
		live: "",
		redirecting: false,
		homeSignature: "",
		sidebarSignature: "",
		headerSignature: ""
	};

	function tr(key) {
		return window.terminaxI18n.conv(key);
	}

	function $(selector, node) {
		return (node || document).querySelector(selector);
	}

	function esc(value) {
		return String(value == null ? "" : value).replace(/[&<>"']/g, function (char) {
			switch (char) {
				case "&":
					return "&amp;";
				case "<":
					return "&lt;";
				case ">":
					return "&gt;";
				case '"':
					return "&quot;";
				default:
					return "&#39;";
			}
		});
	}

	function instancePath(name, suffix) {
		return "/api/instances/" + encodeURIComponent(name) + (suffix || "");
	}

	function find(name) {
		for (var i = 0; i < state.instances.length; i += 1) {
			if (state.instances[i].name === name) {
				return state.instances[i];
			}
		}
		return null;
	}

	function redirectToLogin() {
		if (window.location.pathname === "/login" || state.redirecting) {
			return;
		}
		state.redirecting = true;
		var hash = window.location.hash && window.location.hash.indexOf("#/") === 0 ? window.location.hash : "";
		window.location.replace("/login" + hash);
	}

	function responseError(response) {
		return response
			.json()
			.catch(function () {
				return {};
			})
			.then(function (data) {
				if (response.status === 401) {
					redirectToLogin();
				}
				var error = new Error(data.error || response.statusText);
				error.status = response.status;
				error.code = data.code || "";
				throw error;
			});
	}

	function apiRaw(path, options) {
		options = options || {};
		options.headers = Object.assign({ "Content-Type": "application/json" }, options.headers || {});
		options.credentials = options.credentials || "same-origin";
		return fetch(path, options).then(function (response) {
			if (!response.ok) {
				return responseError(response);
			}
			return response;
		});
	}

	function api(path, options) {
		return apiRaw(path, options).then(function (response) {
			return response.json().catch(function () {
				return {};
			});
		});
	}

	function toast(message, kind) {
		var host = $("#toasts");
		if (!host) {
			return;
		}
		var box = document.createElement("div");
		box.className = "toast " + (kind || "info");
		box.textContent = message;
		host.appendChild(box);
		window.setTimeout(function () {
			box.classList.add("leaving");
			window.setTimeout(function () {
				box.remove();
			}, 200);
		}, 3500);
	}

	function toastError(error) {
		if (!error || error.status === 401) {
			return;
		}
		toast(error.message || String(error), "error");
	}

	var commands = window.TerminaxCommands({
		state: state,
		$: $,
		tr: tr,
		api: api,
		instancePath: instancePath,
		toastError: toastError
	});

	var consoleUi = window.TerminaxConsole({
		state: state,
		$: $,
		tr: tr,
		api: api,
		instancePath: instancePath,
		toastError: toastError,
		find: find,
		applyStatus: applyStatus,
		updateLive: updateLive,
		startInstance: startInstance
	});

	var files = window.TerminaxFiles({
		state: state,
		$: $,
		esc: esc,
		tr: tr,
		api: api,
		apiRaw: apiRaw,
		instancePath: instancePath,
		toast: toast,
		toastError: toastError
	});

	function setSidebarOpen(open) {
		root.classList.toggle("sidebar-open", open);
		var toggle = $("#sidebar-toggle");
		if (toggle) {
			toggle.setAttribute("aria-expanded", open ? "true" : "false");
		}
	}

	/* routing ------------------------------------------------------------- */

	function currentRoute() {
		var hash = window.location.hash.replace(/^#/, "");
		if (hash.indexOf("/i/") !== 0) {
			return { view: "home" };
		}
		var rest = hash.slice(3);
		var views = { "/commands": "instance-commands", "/files": "instance-files" };
		try {
			for (var suffix in views) {
				if (rest.length > suffix.length && rest.slice(-suffix.length) === suffix) {
					return { view: views[suffix], name: decodeURIComponent(rest.slice(0, -suffix.length)) };
				}
			}
			return { view: "instance", name: decodeURIComponent(rest) };
		} catch (error) {
			return { view: "home" };
		}
	}

	function routeTab(route) {
		if (route.view === "instance-commands") {
			return "commands";
		}
		if (route.view === "instance-files") {
			return "files";
		}
		return "console";
	}

	function routeName() {
		var route = currentRoute();
		return route.view === "home" ? "" : route.name;
	}

	function go(name) {
		window.location.hash = name ? "#/i/" + encodeURIComponent(name) : "#/";
	}

	/* rendering ----------------------------------------------------------- */

	function stateLabel(value) {
		if (value === "running") {
			return tr("ui.running");
		}
		if (value === "stopping") {
			return tr("ui.stopping");
		}
		return tr("ui.stopped");
	}

	function badge(item) {
		return (
			'<span class="badge ' +
			esc(item.state) +
			'"><span class="dot ' +
			esc(item.state) +
			'"></span>' +
			stateLabel(item.state) +
			"</span>"
		);
	}

	function uptime(started) {
		var total = Math.max(0, Math.floor((Date.now() - new Date(started).getTime()) / 1000));
		var hours = Math.floor(total / 3600);
		var minutes = Math.floor((total % 3600) / 60);
		var seconds = total % 60;
		function pad(value) {
			return value < 10 ? "0" + value : String(value);
		}
		if (hours > 0) {
			return hours + ":" + pad(minutes) + ":" + pad(seconds);
		}
		return pad(minutes) + ":" + pad(seconds);
	}

	function metaText(item) {
		if (item.state === "running") {
			var parts = [];
			if (item.pid) {
				parts.push(tr("ui.pid") + " " + item.pid);
			}
			if (item.started_at) {
				parts.push(tr("ui.uptime") + " " + uptime(item.started_at));
			}
			return parts.join(" · ");
		}
		if (item.state === "stopping") {
			return tr("ui.waiting_for_exit");
		}
		return item.exit_error || "";
	}

	function actionButtons(item) {
		var html = "";
		if (item.state !== "stopped") {
			html +=
				'<button class="btn btn-danger" type="button" data-action="stop" data-name="' +
				esc(item.name) +
				'"' +
				(item.state === "stopping" ? " disabled" : "") +
				">" +
				tr("ui.stop") +
				"</button>";
		}
		html +=
			'<button class="btn" type="button" data-action="edit" data-name="' +
			esc(item.name) +
			'">' +
			tr("ui.edit") +
			"</button>";
		html +=
			'<button class="btn btn-danger" type="button" data-action="delete" data-name="' +
			esc(item.name) +
			'"' +
			(item.state !== "stopped" ? ' disabled title="' + esc(tr("ui.stop_first")) + '"' : "") +
			">" +
			tr("ui.delete") +
			"</button>";
		return html;
	}

	function homeSignature() {
		return JSON.stringify(
			state.instances.map(function (item) {
				return [
					item.name,
					item.state,
					item.pid || 0,
					item.start_command,
					item.working_dir || "",
					item.exit_error || ""
				];
			})
		);
	}

	function card(item) {
		var href = "#/i/" + encodeURIComponent(item.name);
		return (
			'<a class="card" href="' +
			href +
			'">' +
			'<div class="card-top">' +
			badge(item) +
			(item.pid ? '<span class="card-meta">' + tr("ui.pid") + " " + esc(item.pid) + "</span>" : "") +
			"</div>" +
			"<h2>" +
			esc(item.name) +
			"</h2>" +
			'<code class="command">' +
			esc(item.start_command) +
			"</code>" +
			(item.working_dir ? '<p class="card-cwd">' + esc(item.working_dir) + "</p>" : "") +
			"</a>"
		);
	}

	function viewHome() {
		var body;
		if (!state.instances.length) {
			body =
				'<div class="empty panel">' +
				"<h2>" +
				tr("ui.no_instances") +
				"</h2>" +
				"<p>" +
				tr("ui.no_instances_lead") +
				"</p>" +
				'<button class="btn btn-primary" type="button" data-action="new">' +
				tr("ui.new_instance") +
				"</button>" +
				"</div>";
		} else {
			body = '<div class="instance-grid">' + state.instances.map(card).join("") + "</div>";
		}
		return (
			'<header class="page-head">' +
			'<div><p class="eyebrow">terminax</p><h1>' +
			tr("ui.instances") +
			'</h1><p class="lead">' +
			tr("ui.instances_lead") +
			"</p></div>" +
			'<div class="head-actions"><button class="btn btn-primary" type="button" data-action="new">' +
			tr("ui.new_instance") +
			"</button></div>" +
			"</header>" +
			body
		);
	}

	function footnoteHTML(item) {
		var html = "";
		if (item.stop_command) {
			html +=
				'<p class="footnote"><span data-i18n="ui.stop_command">' +
				tr("ui.stop_command") +
				"</span>: <code>" +
				esc(item.stop_command) +
				"</code></p>";
		}
		if (item.working_dir) {
			html +=
				'<p class="footnote" id="working-dir-footnote"><span data-i18n="ui.working_dir">' +
				tr("ui.working_dir") +
				"</span>: <code>" +
				esc(item.working_dir) +
				"</code></p>";
		}
		return html;
	}

	function viewInstance(item) {
		return (
			'<header class="page-head">' +
			"<div>" +
			'<p class="breadcrumb"><a href="#/" data-i18n="ui.instances">' +
			tr("ui.instances") +
			"</a><span>/</span><span>" +
			esc(item.name) +
			"</span></p>" +
			"<h1>" +
			esc(item.name) +
			"</h1>" +
			'<p class="status-line" id="instance-status">' +
			badge(item) +
			'<span class="status-extra" id="status-extra">' +
			esc(metaText(item)) +
			"</span></p>" +
			"</div>" +
			"</header>" +
			'<section class="panel work-panel">' +
			'<div class="panel-head">' +
			'<div class="panel-tabs" id="panel-tabs" role="tablist">' +
			'<button class="panel-tab active" type="button" role="tab" aria-selected="true" data-tab="console" data-action="show-console" data-i18n="ui.console">' +
			tr("ui.console") +
			"</button>" +
			'<button class="panel-tab" type="button" role="tab" aria-selected="false" data-tab="commands" data-action="show-commands" data-i18n="ui.commands">' +
			tr("ui.commands") +
			"</button>" +
			'<button class="panel-tab" type="button" role="tab" aria-selected="false" data-tab="files" data-action="show-files" data-i18n="ui.files">' +
			tr("ui.files") +
			"</button>" +
			"</div>" +
			'<button class="btn btn-sm btn-ghost" type="button" id="output-clear" data-action="clear-output" data-i18n="ui.clear">' +
			tr("ui.clear") +
			"</button>" +
			"</div>" +
			'<div class="console-view" id="console-view">' +
			'<div class="console" id="console" role="log" aria-live="polite"></div>' +
			'<form class="console-input" id="console-form">' +
			'<input id="console-text" type="text" autocomplete="off" spellcheck="false" maxlength="4096">' +
			'<button class="btn btn-primary" type="submit" id="console-send">' +
			tr("ui.send") +
			"</button>" +
			"</form>" +
			"</div>" +
			'<div class="command-view" id="command-view" hidden>' +
			'<div class="command-output" id="command-output" role="log" aria-live="polite"><p class="command-empty">' +
			tr("ui.command_empty") +
			"</p></div>" +
			'<form class="command-input" id="command-form">' +
			'<input id="command-text" type="text" autocomplete="off" spellcheck="false" maxlength="4096">' +
			'<button class="btn btn-primary" type="submit" id="command-run">' +
			tr("ui.run") +
			"</button>" +
			'<button class="btn btn-danger command-stop" type="button" id="command-stop" data-action="stop-command" data-i18n-title="ui.stop" hidden>' +
			'<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><rect x="6" y="6" width="12" height="12" rx="2" /></svg>' +
			"</button>" +
			"</form>" +
			"</div>" +
			files.view() +
			"</section>" +
			'<div id="instance-footnotes">' +
			footnoteHTML(item) +
			"</div>" +
			'<div class="instance-actions" id="instance-actions">' +
			actionButtons(item) +
			"</div>"
		);
	}

	function sidebarSignature() {
		var route = currentRoute();
		return JSON.stringify([
			route.view,
			route.name || "",
			state.instances.map(function (item) {
				return [item.name, item.state];
			})
		]);
	}

	function updateSidebar() {
		var list = $("#instance-list");
		if (!list) {
			return;
		}
		var signature = sidebarSignature();
		if (signature === state.sidebarSignature) {
			return;
		}
		state.sidebarSignature = signature;
		if (!state.instances.length) {
			list.innerHTML = '<li class="sidebar-empty">' + tr("ui.sidebar_empty") + "</li>";
			return;
		}
		var route = currentRoute();
		var current = route.view === "home" ? "" : route.name;
		list.innerHTML = state.instances
			.map(function (item) {
				var active = item.name === current ? " active" : "";
				return (
					'<li><a class="instance-link' +
					active +
					'" href="#/i/' +
					encodeURIComponent(item.name) +
					'">' +
					'<span class="dot ' +
					esc(item.state) +
					'"></span>' +
					'<span class="instance-name">' +
					esc(item.name) +
					"</span>" +
					'<span class="instance-state">' +
					stateLabel(item.state) +
					"</span></a></li>"
				);
			})
			.join("");
	}

	function updateChrome() {
		var version = $("#version");
		if (version) {
			version.textContent = "terminax " + state.version;
		}
		var dir = $("#data-dir");
		if (dir) {
			dir.textContent = state.dataDir;
			dir.title = state.dataDir;
		}
		updateLogoutButton();
	}

	function updateLive(mode) {
		state.live = mode || "";
		var pill = $("#live-pill");
		var text = $("#live-text");
		if (!pill || !text) {
			return;
		}
		if (!mode) {
			pill.hidden = true;
			return;
		}
		pill.hidden = false;
		pill.classList.toggle("offline", mode === "offline");
		pill.classList.toggle("connecting", mode === "connecting");
		if (mode === "live") {
			text.textContent = tr("ui.live");
		} else if (mode === "offline") {
			text.textContent = tr("ui.offline");
		} else {
			text.textContent = tr("ui.connecting");
		}
	}

	function updateInstanceHeader(item) {
		var signature = JSON.stringify([
			item.name,
			item.state,
			item.pid || 0,
			item.exit_error || "",
			item.started_at || "",
			item.stop_command || "",
			item.working_dir || ""
		]);
		if (signature !== state.headerSignature) {
			state.headerSignature = signature;
			var status = $("#instance-status");
			if (status) {
				status.innerHTML =
					badge(item) + '<span class="status-extra" id="status-extra">' + esc(metaText(item)) + "</span>";
			}
			var actions = $("#instance-actions");
			if (actions) {
				actions.innerHTML = actionButtons(item);
			}
			var footnotes = $("#instance-footnotes");
			if (footnotes) {
				footnotes.innerHTML = footnoteHTML(item);
				var cwdFootnote = $("#working-dir-footnote");
				if (cwdFootnote) {
					cwdFootnote.hidden = state.view !== "instance";
				}
			}
		}
		consoleUi.updateInput(item);
	}

	function sortInstances() {
		state.instances.sort(function (a, b) {
			if (a.name === b.name) {
				return 0;
			}
			return a.name < b.name ? -1 : 1;
		});
	}

	function applyStatus(item) {
		if (!item || !item.name) {
			return;
		}
		var replaced = false;
		for (var i = 0; i < state.instances.length; i += 1) {
			if (state.instances[i].name === item.name) {
				state.instances[i] = item;
				replaced = true;
				break;
			}
		}
		if (!replaced) {
			state.instances.push(item);
			sortInstances();
		}
		updateSidebar();
		if (state.selected === item.name) {
			updateInstanceHeader(item);
		}
	}

	function clearActiveOutput() {
		if (state.view === "instance-commands") {
			commands.clear();
			return;
		}
		if (state.view !== "instance" || !state.selected) {
			return;
		}
		consoleUi.reset(null);
		var name = state.selected;
		api(instancePath(name, "/console/clear"), { method: "POST" }).catch(toastError);
	}

	/* data ---------------------------------------------------------------- */

	function applyInstances(instances) {
		state.instances = instances || [];
		sortInstances();
		updateSidebar();
		if (state.selected) {
			var item = find(state.selected);
			if (!item) {
				go("");
			} else {
				updateInstanceHeader(item);
			}
		}
		if (state.view === "home") {
			var signature = homeSignature();
			var main = $("#main");
			if (main && signature !== state.homeSignature) {
				state.homeSignature = signature;
				main.innerHTML = viewHome();
			}
		}
	}

	function applyRuntimeState(data) {
		applyInstances(data.instances || []);
		commands.syncClears(data.exec_clears || {});
	}

	function closeStateEvents() {
		if (state.events) {
			window.TerminaxStream.close(state.events);
			state.events = null;
		}
	}

	function connectStateEvents() {
		closeStateEvents();
		var source = window.TerminaxStream.open("/api/events", {
			state: function (event, stream) {
				if (state.events !== stream) {
					return;
				}
				var data = window.TerminaxStream.parse(event);
				if (data) {
					applyRuntimeState(data);
				}
			}
		});
		state.events = source;
		source.onerror = function () {
			if (state.events !== source) {
				return;
			}
			refresh(true).catch(function (error) {
				if (error && error.status === 401) {
					redirectToLogin();
				}
			});
		};
	}

	function refresh(silent) {
		return api("/api/state")
			.then(function (data) {
				state.version = data.version || "";
				state.dataDir = data.data_dir || "";
				state.username = data.username || "";
				window.TerminaxHistory.setUser(state.username);
				updateChrome();
				applyRuntimeState(data);
			})
			.catch(function (error) {
				if (!silent && error.status !== 401) {
					toast(error.message, "error");
				}
				throw error;
			});
	}

	function render() {
		var route = currentRoute();
		var item = route.view === "home" ? null : find(route.name);
		if (route.view !== "home" && !item) {
			toast(tr("ui.not_found"), "error");
			go("");
			return;
		}
		var main = $("#main");
		if (!main) {
			return;
		}
		consoleUi.close();
		commands.detach();
		closeForm();
		closeDeleteDialog();
		files.closeAll();
		if (logoutDialog && logoutDialog.open) {
			logoutDialog.close();
		}
		setSidebarOpen(false);
		if (!item || item.name !== state.selected) {
			files.reset();
		}
		state.selected = item ? item.name : "";
		state.view = route.view;
		state.sidebarSignature = "";
		state.headerSignature = "";
		updateSidebar();
		if (item) {
			main.innerHTML = viewInstance(item);
			consoleUi.updateInput(item);
			commands.updateChrome();
			showTab(routeTab(route), false);
			root.classList.add("app-ready");
			return;
		}
		state.homeSignature = homeSignature();
		main.innerHTML = viewHome();
		updateLive("");
		root.classList.add("app-ready");
	}

	function showTab(tab, updateURL) {
		state.view = tab === "commands" ? "instance-commands" : tab === "files" ? "instance-files" : "instance";
		if (tab !== "commands") {
			commands.detach();
		}
		var consoleView = $("#console-view");
		var commandView = $("#command-view");
		var filesView = $("#files-view");
		if (consoleView) {
			consoleView.hidden = tab !== "console";
		}
		if (commandView) {
			commandView.hidden = tab !== "commands";
		}
		if (filesView) {
			filesView.hidden = tab !== "files";
		}
		var clear = $("#output-clear");
		if (clear) {
			clear.hidden = tab === "files";
		}
		var cwdFootnote = $("#working-dir-footnote");
		if (cwdFootnote) {
			cwdFootnote.hidden = tab !== "console";
		}
		document.querySelectorAll("#panel-tabs .panel-tab").forEach(function (button) {
			var active = button.getAttribute("data-tab") === tab;
			button.classList.toggle("active", active);
			button.setAttribute("aria-selected", active ? "true" : "false");
		});
		if (updateURL && state.selected) {
			var suffix = tab === "commands" ? "/commands" : tab === "files" ? "/files" : "";
			window.history.replaceState(null, "", "#/i/" + encodeURIComponent(state.selected) + suffix);
			state.sidebarSignature = "";
			updateSidebar();
		}
		if (tab === "commands") {
			commands.updateChrome();
			if (state.selected) {
				commands.resume(state.selected);
			}
			var input = $("#command-text");
			if (input) {
				input.focus();
			}
		} else if (tab === "files") {
			files.load();
		} else {
			var item = find(state.selected);
			if (item) {
				consoleUi.updateInput(item);
				consoleUi.connect(item.name);
			}
		}
		if (tab !== "console") {
			consoleUi.close();
			updateLive("");
		}
	}

	function showFatal(error) {
		var main = $("#main");
		if (!main) {
			return;
		}
		main.innerHTML =
			'<div class="empty">' +
			'<p class="eyebrow">terminax</p>' +
			"<h1>" +
			tr("ui.load_failed") +
			"</h1>" +
			"<p>" +
			esc(error.message) +
			"</p>" +
			'<button class="btn btn-primary" type="button" data-action="retry">' +
			tr("ui.retry") +
			"</button>" +
			"</div>";
		root.classList.add("app-ready");
	}

	function updateLogoutButton() {
		var button = $("#logout-btn");
		if (!button) {
			return;
		}
		var label = tr("ui.logout") + (state.username ? " · " + state.username : "");
		button.title = label;
		button.setAttribute("aria-label", label);
	}

	function openLogoutDialog() {
		if (logoutDialog) {
			logoutDialog.showModal();
		}
	}

	function closeLogoutDialog() {
		if (logoutDialog && logoutDialog.open) {
			logoutDialog.close();
		}
	}

	function submitLogout(event) {
		event.preventDefault();
		closeLogoutDialog();
		consoleUi.close();
		commands.detach();
		closeStateEvents();
		fetch("/api/logout", { method: "POST", credentials: "same-origin" })
			.catch(function () {
				/* redirect either way */
			})
			.finally(function () {
				window.location.replace("/login");
			});
	}

	function load() {
		refresh(true)
			.then(function () {
				state.loaded = true;
				if (!window.location.hash) {
					window.history.replaceState(null, "", "#/");
				}
				render();
				connectStateEvents();
			})
			.catch(function (error) {
				if (error.status === 401) {
					return;
				}
				state.loaded = false;
				showFatal(error);
			});
	}

	/* actions ------------------------------------------------------------- */

	function openForm(item) {
		setSidebarOpen(false);
		state.editing = item ? item.name : "";
		$("#dialog-title").textContent = tr(item ? "ui.edit_instance" : "ui.new_instance");
		var form = $("#instance-form");
		form.reset();
		form.querySelector('[name="name"]').value = item ? item.name : "";
		form.querySelector('[name="working_dir"]').value = item ? item.working_dir || "" : "";
		form.querySelector('[name="start_command"]').value = item ? item.start_command : "";
		form.querySelector('[name="stop_command"]').value = item ? item.stop_command || "" : "";
		var error = $("#form-error");
		error.hidden = true;
		error.textContent = "";
		instanceDialog.showModal();
		form.querySelector('[name="name"]').focus();
	}

	function closeForm() {
		state.editing = "";
		if (instanceDialog.open) {
			instanceDialog.close();
		}
	}

	function submitForm(event) {
		event.preventDefault();
		var form = event.target;
		var payload = {
			name: form.querySelector('[name="name"]').value.trim(),
			working_dir: form.querySelector('[name="working_dir"]').value.trim(),
			start_command: form.querySelector('[name="start_command"]').value.trim(),
			stop_command: form.querySelector('[name="stop_command"]').value.trim()
		};
		var editing = state.editing;
		var path = editing ? instancePath(editing) : "/api/instances";
		var save = $("#dialog-save");
		save.disabled = true;
		api(path, {
			method: editing ? "PUT" : "POST",
			body: JSON.stringify(payload)
		})
			.then(function (response) {
				closeForm();
				toast(tr(editing ? "ui.instance_updated" : "ui.instance_created"), "success");
				return refresh(true).then(function () {
					var item = response.instance;
					if (!item) {
						render();
						return;
					}
					if (routeName() === item.name) {
						render();
					} else {
						go(item.name);
					}
				});
			})
			.catch(function (error) {
				var box = $("#form-error");
				box.textContent = error.message;
				box.hidden = false;
			})
			.finally(function () {
				save.disabled = false;
			});
	}

	function startInstance(name) {
		api(instancePath(name, "/start"), { method: "POST" })
			.then(function () {
				toast(tr("ui.instance_started"), "success");
				return refresh(true);
			})
			.catch(toastError);
	}

	function stopInstance(name) {
		api(instancePath(name, "/stop"), { method: "POST" })
			.then(function () {
				toast(tr("ui.stop_requested"), "success");
				return refresh(true);
			})
			.catch(toastError);
	}

	function openDeleteDialog(name) {
		state.deleting = name;
		$("#delete-name").textContent = name;
		var error = $("#delete-error");
		error.hidden = true;
		error.textContent = "";
		deleteDialog.showModal();
		var cancel = deleteDialog.querySelector('[data-action="close-delete"]');
		if (cancel) {
			cancel.focus();
		}
	}

	function closeDeleteDialog() {
		state.deleting = "";
		if (deleteDialog.open) {
			deleteDialog.close();
		}
	}

	function submitDelete(event) {
		event.preventDefault();
		var name = state.deleting;
		if (!name) {
			return;
		}
		var confirmButton = $("#delete-confirm");
		confirmButton.disabled = true;
		api(instancePath(name), { method: "DELETE" })
			.then(function () {
				closeDeleteDialog();
				toast(tr("ui.instance_deleted"), "success");
				if (state.selected === name) {
					consoleUi.close();
					commands.detach();
					state.selected = "";
					go("");
				}
				return refresh(true).then(function () {
					if (!routeName()) {
						render();
					}
				});
			})
			.catch(function (error) {
				var box = $("#delete-error");
				box.textContent = error.message;
				box.hidden = false;
			})
			.finally(function () {
				confirmButton.disabled = false;
			});
	}

	/* chrome -------------------------------------------------------------- */

	function refreshLanguage() {
		updateLogoutButton();
		if (state.view === "instance" || state.view === "instance-commands" || state.view === "instance-files") {
			state.sidebarSignature = "";
			state.headerSignature = "";
			updateSidebar();
			var item = find(state.selected);
			if (item) {
				updateInstanceHeader(item);
			}
			commands.updateChrome();
			var consoleEmpty = document.querySelector(".console-empty");
			if (consoleEmpty) {
				consoleEmpty.textContent = tr("ui.empty_console");
			}
			if (state.live) {
				updateLive(state.live);
			}
			files.refresh();
			return;
		}
		if (state.view === "home") {
			state.homeSignature = "";
			render();
		}
	}

	/* wiring -------------------------------------------------------------- */

	function bind() {
		document.addEventListener("click", function (event) {
			if (!(event.target instanceof Element)) {
				return;
			}
			var target = event.target.closest("[data-action]");
			if (!target) {
				return;
			}
			var action = target.getAttribute("data-action");
			var name = target.getAttribute("data-name") || "";
			switch (action) {
				case "skip-main":
					event.preventDefault();
					var main = $("#main");
					if (main) {
						main.focus();
					}
					break;
				case "new":
					event.preventDefault();
					openForm(null);
					break;
				case "close-dialog":
					closeForm();
					break;
				case "edit":
					var editItem = find(name);
					if (editItem) {
						openForm(editItem);
					}
					break;
				case "delete":
					openDeleteDialog(name);
					break;
				case "stop":
					stopInstance(name);
					break;
				case "retry":
					load();
					break;
				case "close-delete":
					closeDeleteDialog();
					break;
				case "show-console":
					showTab("console", true);
					break;
				case "show-commands":
					showTab("commands", true);
					break;
				case "show-files":
					showTab("files", true);
					break;
				case "clear-output":
					clearActiveOutput();
					break;
				case "stop-command":
					commands.stop(state.selected);
					break;
				case "logout":
					event.preventDefault();
					openLogoutDialog();
					break;
				case "close-logout":
					closeLogoutDialog();
					break;
			}
		});

		var submitHandlers = {
			"instance-form": submitForm,
			"console-form": consoleUi.submit,
			"command-form": commands.submit,
			"delete-form": submitDelete,
			"logout-form": submitLogout
		};
		document.addEventListener("submit", function (event) {
			var handler = submitHandlers[event.target.id];
			if (handler) {
				handler(event);
			}
		});

		document.addEventListener("keydown", function (event) {
			if (event.target.id === "console-text") {
				consoleUi.key(event);
				return;
			}
			if (event.target.id === "command-text") {
				commands.key(event);
				return;
			}
			if (event.key === "Escape") {
				setSidebarOpen(false);
			}
		});

		window.addEventListener("hashchange", function () {
			if (state.loaded) {
				render();
			}
		});

		instanceDialog.addEventListener("close", function () {
			state.editing = "";
		});
		deleteDialog.addEventListener("close", function () {
			state.deleting = "";
		});
		var sidebarToggle = $("#sidebar-toggle");
		if (sidebarToggle) {
			sidebarToggle.addEventListener("click", function (event) {
				event.stopPropagation();
				setSidebarOpen(!root.classList.contains("sidebar-open"));
			});
		}
		var sidebarBackdrop = $("#sidebar-backdrop");
		if (sidebarBackdrop) {
			sidebarBackdrop.addEventListener("click", function () {
				setSidebarOpen(false);
			});
		}
		var instanceList = $("#instance-list");
		if (instanceList) {
			instanceList.addEventListener("click", function (event) {
				if (event.target instanceof Element && event.target.closest("a")) {
					setSidebarOpen(false);
				}
			});
		}

		files.bind();
		document.addEventListener("terminax:lang", refreshLanguage);
	}

	function tickUptime() {
		if (!state.selected) {
			return;
		}
		var item = find(state.selected);
		if (!item || item.state !== "running") {
			return;
		}
		var extra = $("#status-extra");
		if (extra) {
			extra.textContent = metaText(item);
		}
	}

	document.addEventListener("DOMContentLoaded", function () {
		bind();
		load();
		window.setInterval(tickUptime, 1000);
	});
})();
