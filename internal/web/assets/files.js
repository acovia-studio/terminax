(function () {
	"use strict";

	window.TerminaxFiles = function (env) {
		var state = env.state;
		var $ = env.$;
		var esc = env.esc;
		var tr = env.tr;
		var api = env.api;
		var apiRaw = env.apiRaw;
		var instancePath = env.instancePath;
		var toast = env.toast;
		var toastError = env.toastError;

		function initialFiles() {
			return { path: "", directory: "", entries: [], loading: false, deleting: [], request: 0 };
		}

		function initialEntry() {
			return { mode: "create", kind: "file", path: "", paths: [] };
		}

		var files = initialFiles();
		var entry = initialEntry();
		var editor = { path: "", eol: "\n" };
		var permissions = { path: "" };
		var entryRequest = 0;
		var deleteRequest = 0;
		var editorRequest = 0;
		var permissionsRequest = 0;
		var detailsRequest = 0;

		var entryDialog = document.getElementById("entry-dialog");
		var fileDeleteDialog = document.getElementById("file-delete-dialog");
		var fileEditorDialog = document.getElementById("file-editor-dialog");
		var fileDetailsDialog = document.getElementById("file-details-dialog");
		var permissionsDialog = document.getElementById("permissions-dialog");
		var fileMenu = document.getElementById("file-menu");

		var fileSelection = {
			active: false,
			paths: Object.create(null),
			reset: function (active) {
				this.active = !!active;
				this.paths = Object.create(null);
			},
			toggle: function () {
				this.reset(!this.active);
			},
			set: function (path, selected) {
				if (selected) {
					this.paths[path] = true;
				} else {
					delete this.paths[path];
				}
			},
			has: function (path) {
				return this.paths[path] === true;
			},
			count: function () {
				return Object.keys(this.paths).length;
			},
			all: function () {
				return Object.keys(this.paths);
			}
		};

		/* files --------------------------------------------------------------- */

		var FILE_ICON_FOLDER =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z" /></svg>';
		var FILE_ICON_FILE =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9Z" /><path d="M14 3v6h6" /></svg>';
		var FILE_ICON_TRASH =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6h18" /><path d="M8 6V4h8v2M19 6l-1 14H6L5 6M10 11v6M14 11v6" /></svg>';
		var FILE_ICON_PARENT =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M19 12H5M11 18l-6-6 6-6" /></svg>';
		var FILE_ICON_MORE =
			'<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg>';
		var FILE_ICON_EDIT =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 20h9" /><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L8 18l-4 1 1-4Z" /></svg>';
		var FILE_ICON_INFO =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 8h.01" /></svg>';
		var FILE_ICON_DOWNLOAD =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3v12M7 10l5 5 5-5M4 19h16" /></svg>';
		var FILE_ICON_COPY =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2" /><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2" /></svg>';
		var FILE_ICON_MOVE =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 7V5h6M4 17v2h6M14 12h7M18 9l3 3-3 3" /><path d="M9 5v14" /></svg>';
		var FILE_ICON_PERMISSIONS =
			'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="5" y="10" width="14" height="10" rx="2" /><path d="M8 10V7a4 4 0 0 1 8 0v3M12 14v2" /></svg>';

		function fileParent(path) {
			var index = path.lastIndexOf("/");
			return index < 0 ? "" : path.slice(0, index);
		}

		function fileJoin(dir, name) {
			return dir ? dir + "/" + name : name;
		}

		function fileBase(path) {
			return path.split("/").pop();
		}

		// Resolve an entry-field value relative to base: "/" = workspace root, "./" or "." = base.
		function resolveEntryPath(base, value) {
			var text = String(value || "")
				.replace(/\\/g, "/")
				.trim();
			if (text === "/") {
				return "";
			}
			if (text.charAt(0) === "/") {
				return text.replace(/^\/+/, "");
			}
			if (text === "." || text === "./") {
				return base || "";
			}
			if (text.slice(0, 2) === "./") {
				return fileJoin(base, text.slice(2));
			}
			return fileJoin(base, text);
		}

		function runSequential(items, operation) {
			var chain = Promise.resolve();
			items.forEach(function (item) {
				chain = chain.then(function () {
					return operation(item);
				});
			});
			return chain;
		}

		function fileFind(path) {
			for (var i = 0; i < files.entries.length; i += 1) {
				if (files.entries[i].path === path) {
					return files.entries[i];
				}
			}
			return null;
		}

		function closeDialog(dialog) {
			if (dialog && dialog.open) {
				dialog.close();
			}
		}

		function setDisabled(selector, disabled) {
			var button = $(selector);
			if (button) {
				button.disabled = disabled;
			}
		}

		function setDialogError(selector, message) {
			var box = $(selector);
			if (!box) {
				return;
			}
			box.textContent = message || "";
			box.hidden = !message;
		}

		function formatFileSize(bytes) {
			if (bytes < 1024) {
				return bytes + " B";
			}
			if (bytes < 1024 * 1024) {
				return (bytes / 1024).toFixed(bytes < 10240 ? 1 : 0) + " KB";
			}
			return (bytes / (1024 * 1024)).toFixed(1) + " MB";
		}

		function updateFilesChrome() {
			var pathNode = $("#files-path");
			var actions = $("#files-actions");
			var selection = $("#files-selection");
			var count = $("#files-selection-count");
			var selected = fileSelection.count();
			if (pathNode) {
				var full = files.directory || "";
				if (files.path) {
					full += (full && full.slice(-1) !== "/" ? "/" : "") + files.path;
				}
				pathNode.textContent = full || "/";
				pathNode.title = full;
				pathNode.hidden = selected > 0;
			}
			if (actions) {
				actions.hidden = selected > 0;
			}
			if (selection) {
				selection.hidden = selected === 0;
			}
			if (count) {
				count.textContent = tr("ui.file_selected_count").replace("{n}", String(selected));
			}
			var toggle = $("#file-select-toggle");
			if (toggle) {
				toggle.classList.toggle("active", fileSelection.active);
				toggle.setAttribute("aria-pressed", fileSelection.active ? "true" : "false");
			}
		}

		function fileRow(entry, parent) {
			var isDir = parent || entry.is_dir;
			var checked = !parent && fileSelection.has(entry.path) ? " checked" : "";
			var checkbox =
				!parent && fileSelection.active
					? '<input class="file-check" type="checkbox" data-path="' +
						esc(entry.path) +
						'" aria-label="' +
						esc(tr("ui.file_select")) +
						'"' +
						checked +
						">"
					: "";
			var icon = parent ? FILE_ICON_PARENT : isDir ? FILE_ICON_FOLDER : FILE_ICON_FILE;
			var name = parent ? tr("ui.file_parent") : entry.name;
			var meta = isDir ? "" : '<span class="file-meta">' + esc(formatFileSize(entry.size)) + "</span>";
			var action = parent ? "file-up" : "file-open";
			var actionPath = parent ? "" : ' data-path="' + esc(entry.path) + '"';
			var actions = parent
				? ""
				: '<button class="icon-btn file-row-action" type="button" data-action="file-menu" data-menu="more" data-path="' +
					esc(entry.path) +
					'" title="' +
					esc(tr("ui.more")) +
					'" aria-label="' +
					esc(tr("ui.more")) +
					'">' +
					FILE_ICON_MORE +
					"</button>" +
					'<button class="icon-btn file-row-action" type="button" data-action="file-menu" data-menu="edit" data-path="' +
					esc(entry.path) +
					'" title="' +
					esc(tr("ui.edit")) +
					'" aria-label="' +
					esc(tr("ui.edit")) +
					'">' +
					FILE_ICON_EDIT +
					"</button>";
			return (
				'<div class="file-row' +
				(isDir ? " dir" : "") +
				(parent ? " file-parent-row" : "") +
				(checked ? " selected" : "") +
				'" role="listitem">' +
				checkbox +
				'<button class="file-open" type="button" data-action="' +
				action +
				'"' +
				actionPath +
				">" +
				icon +
				'<span class="file-name">' +
				esc(name) +
				"</span>" +
				meta +
				"</button>" +
				actions +
				"</div>"
			);
		}

		function renderFiles() {
			var list = $("#file-list");
			if (!list) {
				return;
			}
			updateFilesChrome();
			if (files.loading) {
				list.innerHTML = '<p class="file-loading">' + tr("ui.loading") + "</p>";
				return;
			}
			var rows = [];
			if (files.path) {
				rows.push(fileRow({}, true));
			}
			files.entries.forEach(function (item) {
				rows.push(fileRow(item, false));
			});
			if (files.entries.length === 0) {
				rows.push('<p class="file-empty">' + tr("ui.file_empty") + "</p>");
			}
			list.innerHTML = rows.join("");
		}

		function closeFileMenu() {
			if (fileMenu) {
				fileMenu.hidden = true;
				fileMenu.innerHTML = "";
			}
		}

		function openFileMenu(button, mode, path) {
			if (!fileMenu) {
				return;
			}
			closeFileMenu();
			var items;
			if (mode === "edit") {
				items = [
					{ action: "file-edit", key: "ui.file_editor_title", icon: FILE_ICON_EDIT },
					{ action: "file-rename", key: "ui.file_rename", icon: FILE_ICON_EDIT },
					{ action: "file-permissions", key: "ui.file_permissions", icon: FILE_ICON_PERMISSIONS }
				];
			} else if (mode === "batch") {
				items = [
					{ action: "file-copy-selected", key: "ui.copy", icon: FILE_ICON_COPY },
					{ action: "file-move-selected", key: "ui.move", icon: FILE_ICON_MOVE },
					{ action: "file-delete-selected", key: "ui.delete", icon: FILE_ICON_TRASH, danger: true }
				];
			} else {
				items = [
					{ action: "file-details", key: "ui.details", icon: FILE_ICON_INFO },
					{ action: "file-download", key: "ui.download", icon: FILE_ICON_DOWNLOAD },
					{ action: "file-copy", key: "ui.copy", icon: FILE_ICON_COPY },
					{ action: "file-move", key: "ui.move", icon: FILE_ICON_MOVE },
					{ action: "file-delete", key: "ui.delete", icon: FILE_ICON_TRASH, danger: true }
				];
			}
			fileMenu.innerHTML = items
				.map(function (item) {
					return (
						'<button class="file-menu-item' +
						(item.danger ? " danger" : "") +
						'" type="button" data-action="' +
						item.action +
						'" data-path="' +
						esc(path) +
						'">' +
						item.icon +
						"<span>" +
						esc(tr(item.key)) +
						"</span></button>"
					);
				})
				.join("");
			fileMenu.hidden = false;
			var menuRect = fileMenu.getBoundingClientRect();
			var rect = button.getBoundingClientRect();
			var left = Math.min(rect.right - menuRect.width, window.innerWidth - menuRect.width - 8);
			var top = rect.bottom + 4;
			if (top + menuRect.height > window.innerHeight - 8) {
				top = rect.top - menuRect.height - 4;
			}
			fileMenu.style.left = Math.max(8, left) + "px";
			fileMenu.style.top = Math.max(8, top) + "px";
		}

		function isPermissionError(error) {
			return !!error && (error.code === "permission" || error.status === 403);
		}

		function showFileError(error) {
			if (!error || error.status === 401) {
				return;
			}
			var message =
				error.code === "binary"
					? tr("ui.file_binary")
					: error.code === "too_large"
						? tr("ui.file_too_large")
						: isPermissionError(error)
							? tr("ui.file_permission_denied")
							: error.message;
			toast(message, "error");
		}

		function showFileDetails(path) {
			var instanceName = state.selected;
			var request = ++detailsRequest;
			api(instancePath(instanceName, "/files/details?path=" + encodeURIComponent(path)))
				.then(function (data) {
					if (state.selected !== instanceName || state.view !== "instance-files" || request !== detailsRequest) {
						return;
					}
					var file = data.file || {};
					var pathNode = $("#file-details-path");
					if (pathNode) {
						pathNode.textContent = file.path;
					}
					var list = $("#file-details-list");
					if (list) {
						var entries = [
							[tr("ui.file_type"), tr(file.is_dir ? "ui.file_kind_dir" : "ui.file_kind_file")],
							[tr("ui.file_size"), file.is_dir ? "-" : formatFileSize(file.size)],
							[tr("ui.file_modified"), new Date(file.modified).toLocaleString()],
							[tr("ui.file_permissions_name"), file.permissions],
							[tr("ui.file_path"), file.path]
						];
						list.innerHTML = entries
							.map(function (item) {
								return "<dt>" + esc(item[0]) + "</dt><dd>" + esc(item[1]) + "</dd>";
							})
							.join("");
					}
					if (fileDetailsDialog) {
						fileDetailsDialog.showModal();
					}
				})
				.catch(function (error) {
					if (state.selected === instanceName && state.view === "instance-files" && request === detailsRequest) {
						showFileError(error);
					}
				});
		}

		function downloadFile(path) {
			var instanceName = state.selected;
			if (!instanceName) {
				return;
			}
			api(instancePath(instanceName, "/files/details?path=" + encodeURIComponent(path)))
				.then(function (data) {
					if (state.selected !== instanceName) {
						return;
					}
					var link = document.createElement("a");
					link.href = instancePath(instanceName, "/files/download?path=" + encodeURIComponent(path));
					document.body.appendChild(link);
					link.click();
					link.remove();
				})
				.catch(showFileError);
		}

		function openPermissionsDialog(path) {
			var instanceName = state.selected;
			var request = ++permissionsRequest;
			api(instancePath(instanceName, "/files/details?path=" + encodeURIComponent(path)))
				.then(function (data) {
					if (state.selected !== instanceName || state.view !== "instance-files" || request !== permissionsRequest) {
						return;
					}
					var file = data.file || {};
					permissions.path = file.path || path;
					var pathNode = $("#permissions-path");
					if (pathNode) {
						pathNode.textContent = permissions.path;
					}
					var input = $("#permissions-mode");
					if (input) {
						input.value = file.permissions || "";
					}
					setDialogError("#permissions-error", "");
					setDisabled("#permissions-save", false);
					if (permissionsDialog) {
						permissionsDialog.showModal();
						if (input) {
							input.focus();
							input.select();
						}
					}
				})
				.catch(function (error) {
					if (state.selected === instanceName && state.view === "instance-files" && request === permissionsRequest) {
						showFileError(error);
					}
				});
		}

		function closePermissionsDialog() {
			closeDialog(permissionsDialog);
		}

		function submitPermissions(event) {
			event.preventDefault();
			var instanceName = state.selected;
			var input = $("#permissions-mode");
			if (!instanceName || !permissions.path || !input) {
				return;
			}
			var request = ++permissionsRequest;
			setDialogError("#permissions-error", "");
			setDisabled("#permissions-save", true);
			api(instancePath(instanceName, "/files/mode"), {
				method: "PUT",
				body: JSON.stringify({ path: permissions.path, mode: input.value.trim() })
			})
				.then(function () {
					if (state.selected !== instanceName) {
						return;
					}
					if (request === permissionsRequest) {
						closePermissionsDialog();
					}
					toast(tr("ui.file_permissions_changed"), "success");
					loadFiles(files.path);
				})
				.catch(function (failure) {
					if (state.selected === instanceName && request === permissionsRequest) {
						var message = isPermissionError(failure) ? tr("ui.file_permission_denied") : failure.message;
						setDialogError("#permissions-error", message);
					}
				})
				.finally(function () {
					if (request === permissionsRequest) {
						setDisabled("#permissions-save", false);
					}
				});
		}

		function loadFiles(path) {
			if (!state.selected) {
				return;
			}
			var instanceName = state.selected;
			var request = files.request + 1;
			files.request = request;
			fileSelection.reset(false);
			files.loading = true;
			renderFiles();
			api(instancePath(instanceName, "/files?path=" + encodeURIComponent(path || "")))
				.then(function (data) {
					if (state.selected !== instanceName || files.request !== request) {
						return;
					}
					files.path = data.path || "";
					files.directory = data.directory || "";
					files.entries = data.entries || [];
					files.loading = false;
					renderFiles();
				})
				.catch(function (error) {
					if (state.selected !== instanceName || files.request !== request) {
						return;
					}
					files.loading = false;
					renderFiles();
					toastError(error);
				});
		}

		function openFileEditor(path) {
			var instanceName = state.selected;
			if (!instanceName) {
				return;
			}
			var request = ++editorRequest;
			api(instancePath(instanceName, "/file?path=" + encodeURIComponent(path)))
				.then(function (data) {
					if (state.selected !== instanceName || state.view !== "instance-files" || request !== editorRequest) {
						return;
					}
					var file = data.file || {};
					editor.path = file.path || path;
					editor.eol = String(file.content || "").indexOf("\r\n") >= 0 ? "\r\n" : "\n";
					setDialogError("#file-editor-error", "");
					var pathNode = $("#file-editor-path");
					if (pathNode) {
						pathNode.textContent = (files.directory ? files.directory + "/" : "") + editor.path;
					}
					var text = $("#file-editor-text");
					if (text) {
						text.value = file.content || "";
					}
					var save = $("#file-editor-save");
					if (save) {
						save.disabled = false;
					}
					if (fileEditorDialog) {
						fileEditorDialog.showModal();
						if (text) {
							text.focus();
							text.setSelectionRange(0, 0);
						}
					}
				})
				.catch(function (error) {
					if (state.selected === instanceName && state.view === "instance-files" && request === editorRequest) {
						showFileError(error);
					}
				});
		}

		function closeFileEditor() {
			closeDialog(fileEditorDialog);
		}

		function submitFileEditor(event) {
			event.preventDefault();
			var instanceName = state.selected;
			if (!instanceName || !editor.path) {
				return;
			}
			var request = ++editorRequest;
			setDialogError("#file-editor-error", "");
			setDisabled("#file-editor-save", true);
			var text = $("#file-editor-text").value;
			if (editor.eol === "\r\n") {
				text = text.replace(/\r?\n/g, "\r\n");
			}
			apiRaw(instancePath(instanceName, "/file?path=" + encodeURIComponent(editor.path)), {
				method: "PUT",
				headers: { "Content-Type": "text/plain; charset=utf-8" },
				body: text
			})
				.then(function () {
					if (state.selected !== instanceName) {
						return;
					}
					if (request === editorRequest) {
						closeFileEditor();
					}
					toast(tr("ui.file_saved"), "success");
				})
				.catch(function (failure) {
					if (state.selected === instanceName && request === editorRequest) {
						var message = isPermissionError(failure) ? tr("ui.file_permission_denied") : failure.message;
						setDialogError("#file-editor-error", message);
					}
				})
				.finally(function () {
					if (request === editorRequest) {
						setDisabled("#file-editor-save", false);
					}
				});
		}

		function syncEntryDialog() {
			var title = $("#entry-title");
			var label = $("#entry-label");
			var confirm = $("#entry-confirm");
			var mode = entry.mode;
			var titleKey = "ui.file_new";
			var labelKey = "ui.file_name";
			var confirmKey = "ui.file_create";
			if (mode === "rename") {
				titleKey = "ui.file_rename_title";
				confirmKey = "ui.save";
			} else if (mode === "copy") {
				titleKey = "ui.file_copy_title";
				labelKey = "ui.file_destination";
				confirmKey = "ui.copy";
			} else if (mode === "move") {
				titleKey = "ui.file_move_title";
				labelKey = "ui.file_destination";
				confirmKey = "ui.move";
			} else if (mode === "copy-selected") {
				titleKey = "ui.file_copy_selected_title";
				labelKey = "ui.file_destination_folder";
				confirmKey = "ui.copy";
			} else if (mode === "move-selected") {
				titleKey = "ui.file_move_selected_title";
				labelKey = "ui.file_destination_folder";
				confirmKey = "ui.move";
			} else if (entry.kind === "dir") {
				titleKey = "ui.file_new_dir";
			}
			if (title) {
				title.textContent = tr(titleKey);
			}
			if (label) {
				label.textContent = tr(labelKey);
			}
			if (confirm) {
				confirm.textContent = tr(confirmKey);
			}
		}

		function showEntryDialog(nextEntry, value) {
			entry = nextEntry;
			entryRequest += 1;
			var form = $("#entry-form");
			if (!form) {
				return;
			}
			form.reset();
			var input = $("#entry-name");
			if (input) {
				input.value = value;
				input.placeholder =
					entry.mode === "copy-selected" || entry.mode === "move-selected" ? tr("ui.file_destination_hint") : "";
			}
			setDialogError("#entry-error", "");
			setDisabled("#entry-confirm", false);
			syncEntryDialog();
			if (entryDialog) {
				entryDialog.showModal();
				if (input) {
					input.focus();
					input.select();
				}
			}
		}

		function openEntryDialog(mode, kind, item) {
			var value = "";
			if (item) {
				if (mode === "copy") {
					value = fileBase(item.path) + ".copy";
				} else if (mode === "move") {
					value = fileBase(item.path);
				} else {
					value = item.name || fileBase(item.path);
				}
			}
			showEntryDialog({ mode: mode, kind: kind || "file", path: item ? item.path : "", paths: [] }, value);
		}

		function openSelectedEntryDialog(mode) {
			var paths = fileSelection.all();
			if (!paths.length) {
				return;
			}
			showEntryDialog({ mode: mode, kind: "batch", path: "", paths: paths }, "");
		}

		function closeEntryDialog() {
			closeDialog(entryDialog);
		}

		function submitEntryForm(event) {
			event.preventDefault();
			var instanceName = state.selected;
			if (!instanceName) {
				return;
			}
			var token = ++entryRequest;
			var nameInput = $("#entry-name");
			var entryName = nameInput ? nameInput.value.trim() : "";
			var mode = entry.mode;
			setDialogError("#entry-error", "");
			if (entryName === "") {
				setDialogError("#entry-error", tr("ui.file_entry_required"));
				if (nameInput) {
					nameInput.focus();
				}
				return;
			}
			setDisabled("#entry-confirm", true);
			var successKey;
			var request;
			if (mode === "rename") {
				successKey = "ui.file_renamed";
				request = api(instancePath(instanceName, "/files/rename"), {
					method: "POST",
					body: JSON.stringify({ from: entry.path, to: resolveEntryPath(fileParent(entry.path), entryName) })
				});
			} else if (mode === "copy" || mode === "move") {
				successKey = mode === "copy" ? "ui.file_copied" : "ui.file_moved";
				request = api(instancePath(instanceName, mode === "copy" ? "/files/copy" : "/files/rename"), {
					method: "POST",
					body: JSON.stringify({ from: entry.path, to: resolveEntryPath(files.path, entryName) })
				});
			} else if (mode === "copy-selected" || mode === "move-selected") {
				var copying = mode === "copy-selected";
				successKey = copying ? "ui.file_copied" : "ui.file_moved";
				var endpoint = instancePath(instanceName, copying ? "/files/copy" : "/files/rename");
				var targetDir = resolveEntryPath(files.path, entryName);
				request = runSequential(entry.paths, function (path) {
					return api(endpoint, {
						method: "POST",
						body: JSON.stringify({ from: path, to: fileJoin(targetDir, fileBase(path)) })
					});
				});
			} else {
				successKey = "ui.file_created";
				request = api(instancePath(instanceName, "/files"), {
					method: "POST",
					body: JSON.stringify({ path: resolveEntryPath(files.path, entryName), kind: entry.kind })
				});
			}
			request
				.then(function () {
					if (state.selected !== instanceName) {
						return;
					}
					if (token === entryRequest) {
						closeEntryDialog();
					}
					toast(tr(successKey), "success");
					loadFiles(files.path);
				})
				.catch(function (failure) {
					if (state.selected !== instanceName) {
						return;
					}
					if (token === entryRequest) {
						setDialogError("#entry-error", failure.message);
					}
					loadFiles(files.path);
				})
				.finally(function () {
					if (token === entryRequest) {
						setDisabled("#entry-confirm", false);
					}
				});
		}

		function openFileDeleteDialog(paths) {
			files.deleting = paths;
			deleteRequest += 1;
			var name = $("#file-delete-name");
			var title = $("#file-delete-title");
			if (name) {
				name.textContent =
					paths.length === 1 ? paths[0] : tr("ui.file_selected_count").replace("{n}", String(paths.length));
			}
			if (title) {
				title.textContent = tr(paths.length === 1 ? "ui.file_delete_title" : "ui.file_delete_selected_title");
			}
			setDialogError("#file-delete-error", "");
			setDisabled("#file-delete-confirm", false);
			if (fileDeleteDialog) {
				fileDeleteDialog.showModal();
			}
		}

		function closeFileDeleteDialog() {
			closeDialog(fileDeleteDialog);
		}

		function submitFileDelete(event) {
			event.preventDefault();
			var instanceName = state.selected;
			var paths = files.deleting;
			if (!instanceName || !paths.length) {
				return;
			}
			var request = ++deleteRequest;
			setDisabled("#file-delete-confirm", true);
			runSequential(paths, function (path) {
				return api(instancePath(instanceName, "/files?path=" + encodeURIComponent(path)), {
					method: "DELETE"
				});
			})
				.then(function () {
					if (state.selected !== instanceName) {
						return;
					}
					if (request === deleteRequest) {
						closeFileDeleteDialog();
					}
					toast(tr("ui.file_deleted"), "success");
					loadFiles(files.path);
				})
				.catch(function (failure) {
					if (state.selected !== instanceName) {
						return;
					}
					if (request === deleteRequest) {
						setDialogError("#file-delete-error", failure.message);
					}
					loadFiles(files.path);
				})
				.finally(function () {
					if (request === deleteRequest) {
						setDisabled("#file-delete-confirm", false);
					}
				});
		}

		function view() {
			return (
				'<div class="files-view" id="files-view" hidden>' +
				'<div class="files-toolbar">' +
				'<code class="files-path" id="files-path"></code>' +
				'<div class="files-actions" id="files-actions">' +
				'<button class="icon-btn" id="file-select-toggle" type="button" data-action="file-select-mode" title="' +
				esc(tr("ui.file_select")) +
				'" aria-label="' +
				esc(tr("ui.file_select")) +
				'" aria-pressed="false" data-i18n-title="ui.file_select" data-i18n-aria-label="ui.file_select">' +
				'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m9 11 3 3L22 4" /><path d="M21 12v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11" /></svg>' +
				"</button>" +
				'<button class="icon-btn" type="button" data-action="file-new" data-kind="file" title="' +
				esc(tr("ui.file_new")) +
				'" aria-label="' +
				esc(tr("ui.file_new")) +
				'" data-i18n-title="ui.file_new" data-i18n-aria-label="ui.file_new">' +
				'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9Z" /><path d="M14 3v6h6M12 12v6M9 15h6" /></svg>' +
				"</button>" +
				'<button class="icon-btn" type="button" data-action="file-new" data-kind="dir" title="' +
				esc(tr("ui.file_new_dir")) +
				'" aria-label="' +
				esc(tr("ui.file_new_dir")) +
				'" data-i18n-title="ui.file_new_dir" data-i18n-aria-label="ui.file_new_dir">' +
				'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z" /><path d="M12 11v4M10 13h4" /></svg>' +
				"</button>" +
				'<button class="icon-btn" type="button" data-action="file-refresh" title="' +
				esc(tr("ui.file_refresh")) +
				'" aria-label="' +
				esc(tr("ui.file_refresh")) +
				'" data-i18n-title="ui.file_refresh" data-i18n-aria-label="ui.file_refresh">' +
				'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.6-6.4" /><path d="M21 3v6h-6" /></svg>' +
				"</button>" +
				"</div>" +
				'<div class="files-selection" id="files-selection" hidden>' +
				'<span class="files-selection-count" id="files-selection-count"></span>' +
				'<button class="btn btn-sm btn-ghost" type="button" data-action="file-select-clear" data-i18n="ui.clear">' +
				tr("ui.clear") +
				"</button>" +
				'<button class="icon-btn" type="button" data-action="file-menu" data-menu="batch" title="' +
				esc(tr("ui.more")) +
				'" aria-label="' +
				esc(tr("ui.more")) +
				'" data-i18n-title="ui.more" data-i18n-aria-label="ui.more">' +
				FILE_ICON_MORE +
				"</button>" +
				"</div>" +
				"</div>" +
				'<div class="file-list" id="file-list" role="list"></div>' +
				"</div>"
			);
		}

		function pathOf(target) {
			return target.getAttribute("data-path") || "";
		}

		function openFileEntryDialog(mode, path) {
			var item = fileFind(path) || { path: path, name: fileBase(path), is_dir: false };
			openEntryDialog(mode, item.is_dir ? "dir" : "file", item);
		}

		var clickActions = {
			"file-menu": function (target) {
				openFileMenu(target, target.getAttribute("data-menu") || "more", pathOf(target));
			},
			"file-select-mode": function () {
				fileSelection.toggle();
				renderFiles();
			},
			"file-select-clear": function () {
				fileSelection.reset(false);
				renderFiles();
			},
			"file-copy-selected": function () {
				openSelectedEntryDialog("copy-selected");
			},
			"file-move-selected": function () {
				openSelectedEntryDialog("move-selected");
			},
			"file-delete-selected": function () {
				openFileDeleteDialog(fileSelection.all());
			},
			"file-up": function () {
				loadFiles(fileParent(files.path));
			},
			"file-new": function (target) {
				openEntryDialog("create", target.getAttribute("data-kind") || "file", null);
			},
			"file-refresh": function () {
				loadFiles(files.path);
			},
			"file-open": function (target) {
				var path = pathOf(target);
				var item = fileFind(path);
				if (item && item.is_dir) {
					loadFiles(item.path);
				} else if (path) {
					openFileEditor(path);
				}
			},
			"file-edit": function (target) {
				openFileEditor(pathOf(target));
			},
			"file-details": function (target) {
				showFileDetails(pathOf(target));
			},
			"file-download": function (target) {
				downloadFile(pathOf(target));
			},
			"file-copy": function (target) {
				openFileEntryDialog("copy", pathOf(target));
			},
			"file-move": function (target) {
				openFileEntryDialog("move", pathOf(target));
			},
			"file-permissions": function (target) {
				openPermissionsDialog(pathOf(target));
			},
			"file-rename": function (target) {
				openFileEntryDialog("rename", pathOf(target));
			},
			"file-delete": function (target) {
				openFileDeleteDialog([pathOf(target)]);
			},
			"close-entry": closeEntryDialog,
			"close-file-delete": closeFileDeleteDialog,
			"close-file-editor": closeFileEditor,
			"close-file-details": function () {
				closeDialog(fileDetailsDialog);
			},
			"close-permissions": closePermissionsDialog
		};

		function handleClick(event) {
			if (!(event.target instanceof Element)) {
				return;
			}
			var target = event.target.closest("[data-action]");
			if (!target) {
				return;
			}
			var action = target.getAttribute("data-action");
			var handler = clickActions[action];
			if (!handler) {
				return;
			}
			if (action !== "file-menu") {
				closeFileMenu();
			}
			handler(target);
		}

		function bind() {
			document.addEventListener("click", handleClick);
			document.addEventListener("click", function (event) {
				if (!(event.target instanceof Element)) {
					return;
				}
				if (!event.target.closest("#file-menu") && !event.target.closest('[data-action="file-menu"]')) {
					closeFileMenu();
				}
			});
			document.addEventListener("change", function (event) {
				if (!(event.target instanceof HTMLInputElement) || !event.target.classList.contains("file-check")) {
					return;
				}
				var path = event.target.getAttribute("data-path") || "";
				fileSelection.set(path, event.target.checked);
				var row = event.target.closest(".file-row");
				if (row) {
					row.classList.toggle("selected", event.target.checked);
				}
				updateFilesChrome();
			});
			var submitHandlers = {
				"entry-form": submitEntryForm,
				"file-delete-form": submitFileDelete,
				"file-editor-form": submitFileEditor,
				"permissions-form": submitPermissions
			};
			document.addEventListener("submit", function (event) {
				var handler = submitHandlers[event.target.id];
				if (handler) {
					handler(event);
				}
			});
			document.addEventListener("keydown", function (event) {
				if (event.key === "Escape") {
					closeFileMenu();
				}
			});
			window.addEventListener("resize", closeFileMenu);
			document.addEventListener("scroll", closeFileMenu, true);
			if (entryDialog) {
				entryDialog.addEventListener("close", function () {
					entry = initialEntry();
				});
			}
			if (fileDeleteDialog) {
				fileDeleteDialog.addEventListener("close", function () {
					files.deleting = [];
				});
			}
			if (fileEditorDialog) {
				fileEditorDialog.addEventListener("close", function () {
					editor.path = "";
					editor.eol = "\n";
				});
			}
			if (fileDetailsDialog) {
				fileDetailsDialog.addEventListener("close", function () {
					var path = $("#file-details-path");
					if (path) {
						path.textContent = "";
					}
				});
			}
			if (permissionsDialog) {
				permissionsDialog.addEventListener("close", function () {
					permissions.path = "";
				});
			}
		}

		return {
			view: view,
			bind: bind,
			reset: function () {
				files = initialFiles();
				entry = initialEntry();
				editor = { path: "", eol: "\n" };
				permissions = { path: "" };
				entryRequest += 1;
				deleteRequest += 1;
				editorRequest += 1;
				permissionsRequest += 1;
				detailsRequest += 1;
				fileSelection.reset(false);
			},
			load: function () {
				loadFiles(files.path);
			},
			refresh: function () {
				renderFiles();
				syncEntryDialog();
				closeFileMenu();
			},
			closeAll: function () {
				closeFileMenu();
				closeEntryDialog();
				closeFileDeleteDialog();
				closeFileEditor();
				closePermissionsDialog();
				closeDialog(fileDetailsDialog);
			}
		};
	};
})();
