(function () {
	"use strict";

	window.TerminaxConsole = function (env) {
		var state = env.state;
		var $ = env.$;
		var tr = env.tr;
		var api = env.api;
		var instancePath = env.instancePath;
		var toastError = env.toastError;
		var find = env.find;
		var applyStatus = env.applyStatus;
		var updateLive = env.updateLive;
		var startInstance = env.startInstance;

		var consoleHistory = window.TerminaxHistory.input("terminax-console-history:");
		var source = null;

		function updateInputState(item) {
			var input = $("#console-text");
			var send = $("#console-send");
			var running = !!item && item.state === "running";
			var stopping = !!item && item.state === "stopping";
			if (input) {
				input.disabled = !running;
			}
			if (send) {
				send.textContent = tr(stopping ? "ui.stopping" : running ? "ui.send" : "ui.start");
				send.disabled = stopping;
			}
		}

		/* console ------------------------------------------------------------- */

		function closeConsole() {
			if (source) {
				window.TerminaxStream.close(source);
				source = null;
			}
		}

		function resetConsole(lines) {
			var consoleNode = $("#console");
			if (!consoleNode) {
				return;
			}
			consoleNode.innerHTML = "";
			if (!lines || !lines.length) {
				consoleNode.innerHTML = '<p class="console-empty">' + tr("ui.empty_console") + "</p>";
				return;
			}
			lines.forEach(function (line) {
				appendLine(line, true);
			});
			consoleNode.scrollTop = consoleNode.scrollHeight;
		}

		function appendLine(line, batch) {
			var consoleNode = $("#console");
			if (!consoleNode) {
				return;
			}
			var empty = consoleNode.querySelector(".console-empty");
			if (empty) {
				empty.remove();
			}
			var row = document.createElement("div");
			row.className = "console-line " + (line.kind || "out");
			row.textContent = line.kind === "in" ? "> " + line.text : line.text;
			var atBottom = consoleNode.scrollTop + consoleNode.clientHeight >= consoleNode.scrollHeight - 24;
			consoleNode.appendChild(row);
			while (consoleNode.childElementCount > 2000) {
				consoleNode.removeChild(consoleNode.firstElementChild);
			}
			if (!batch && atBottom) {
				consoleNode.scrollTop = consoleNode.scrollHeight;
			}
		}

		function connectConsole(name) {
			closeConsole();
			consoleHistory.forName(name).reset();
			updateLive("connecting");
			var current = window.TerminaxStream.open(instancePath(name, "/console"), {
				snapshot: function (event, stream) {
					if (source !== stream) {
						return;
					}
					var snapshot = window.TerminaxStream.parse(event);
					if (!snapshot) {
						return;
					}
					applyStatus(snapshot.status);
					resetConsole(snapshot.lines);
					updateLive("live");
				},
				line: function (event, stream) {
					if (source !== stream) {
						return;
					}
					var line = window.TerminaxStream.parse(event);
					if (line) {
						appendLine(line, false);
					}
				},
				status: function (event, stream) {
					if (source !== stream) {
						return;
					}
					var status = window.TerminaxStream.parse(event);
					if (status) {
						applyStatus(status);
					}
				},
				clear: function (event, stream) {
					if (source === stream) {
						resetConsole(null);
					}
				}
			});
			source = current;
			current.onopen = function () {
				if (source === current) {
					updateLive("live");
				}
			};
			current.onerror = function () {
				if (source === current) {
					updateLive("offline");
				}
			};
		}

		function submitConsole(event) {
			event.preventDefault();
			var item = find(state.selected);
			var input = $("#console-text");
			if (!item || !input) {
				return;
			}
			if (item.state === "stopping") {
				return;
			}
			if (item.state !== "running") {
				startInstance(item.name);
				input.focus();
				return;
			}
			var text = input.value;
			if (text === "") {
				input.focus();
				return;
			}
			input.value = "";
			consoleHistory.add(item.name, text);
			api(instancePath(item.name, "/input"), {
				method: "POST",
				body: JSON.stringify({ text: text })
			}).catch(toastError);
			input.focus();
		}

		function handleConsoleKey(event) {
			consoleHistory.navigate(event, state.selected);
		}

		return {
			updateInput: updateInputState,
			close: closeConsole,
			reset: resetConsole,
			connect: connectConsole,
			submit: submitConsole,
			key: handleConsoleKey
		};
	};
})();
