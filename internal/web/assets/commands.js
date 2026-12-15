(function () {
	"use strict";

	window.TerminaxCommands = function (env) {
		var state = env.state;
		var $ = env.$;
		var tr = env.tr;
		var api = env.api;
		var instancePath = env.instancePath;
		var toastError = env.toastError;

		var commandHistory = window.TerminaxHistory.input("terminax-history:");
		var session = {
			instance: "",
			loaded: false,
			sequence: 0,
			cleared: 0,
			running: false,
			source: null
		};

		/* command runner ------------------------------------------------------ */

		function resetCommandOutput() {
			var output = $("#command-output");
			if (!output) {
				return;
			}
			output.innerHTML = '<p class="command-empty">' + tr("ui.command_empty") + "</p>";
		}

		function clearCommandOutput() {
			resetCommandOutput();
			if (!state.selected) {
				return;
			}
			api(instancePath(state.selected, "/exec/clear"), { method: "POST" }).catch(toastError);
		}

		function appendCommandLine(kind, text) {
			var output = $("#command-output");
			if (!output) {
				return;
			}
			var empty = output.querySelector(".command-empty");
			if (empty) {
				empty.remove();
			}
			var row = document.createElement("div");
			row.className = "command-line " + kind;
			row.textContent = text;
			var atBottom = output.scrollTop + output.clientHeight >= output.scrollHeight - 24;
			output.appendChild(row);
			while (output.childElementCount > 2048) {
				output.removeChild(output.firstElementChild);
			}
			if (atBottom) {
				output.scrollTop = output.scrollHeight;
			}
		}

		function setRunnerButton() {
			var running = session.running;
			var stop = $("#command-stop");
			var run = $("#command-run");
			var input = $("#command-text");
			if (stop) {
				stop.hidden = !running;
				stop.title = tr("ui.stop");
				stop.setAttribute("aria-label", tr("ui.stop"));
			}
			if (run) {
				run.textContent = tr(running ? "ui.send" : "ui.run");
			}
			if (input) {
				input.placeholder = tr(running ? "ui.command_stdin_placeholder" : "ui.command_runner_placeholder");
			}
		}

		function updateCommandChrome() {
			var empty = document.querySelector(".command-empty");
			if (empty) {
				empty.textContent = tr("ui.command_empty");
			}
			setRunnerButton();
		}

		function closeStream() {
			if (session.source) {
				window.TerminaxStream.close(session.source);
				session.source = null;
			}
		}

		function detach() {
			closeStream();
			if (session.instance) {
				commandHistory.reset(session.instance);
			}
			session.instance = "";
			session.loaded = false;
			session.sequence = 0;
			session.cleared = 0;
			session.running = false;
			setRunnerButton();
		}

		function apply(name, job, reset) {
			session.instance = name;
			if (reset) {
				resetCommandOutput();
				session.sequence = 0;
				session.cleared = 0;
			}
			if (typeof job.cleared === "number" && job.cleared !== session.cleared) {
				resetCommandOutput();
				session.sequence = 0;
				session.cleared = job.cleared;
			}
			session.loaded = true;
			(job.lines || []).forEach(function (line) {
				if (line.seq <= session.sequence) {
					return;
				}
				var kind =
					line.stream === "cmd" ? "cmd" : line.stream === "sys" ? "sys" : line.stream === "stderr" ? "err" : "out";
				appendCommandLine(kind, line.text);
				session.sequence = line.seq;
			});
			session.running = !!job.running;
			setRunnerButton();
			if (job.running) {
				return;
			}
			if (state.view === "instance-commands") {
				var input = $("#command-text");
				if (input) {
					input.focus();
				}
			}
		}

		function watch(name, after, reset) {
			closeStream();
			var source = window.TerminaxStream.open(instancePath(name, "/exec/stream?after=" + after), {
				snapshot: function (event, stream) {
					if (session.source !== stream || state.selected !== name) {
						return;
					}
					var job = window.TerminaxStream.parse(event);
					if (!job) {
						return;
					}
					apply(name, job, reset);
					reset = false;
					if (!job.running) {
						closeStream();
					}
				},
				update: function (event, stream) {
					if (session.source !== stream || state.selected !== name) {
						return;
					}
					var job = window.TerminaxStream.parse(event);
					if (!job) {
						return;
					}
					apply(name, job, false);
					if (!job.running) {
						closeStream();
					}
				},
				idle: function (event, stream) {
					if (session.source !== stream) {
						return;
					}
					closeStream();
					if (state.selected === name) {
						detach();
						resetCommandOutput();
					}
				}
			});
			session.source = source;
		}

		function load(name) {
			closeStream();
			session.instance = name;
			session.loaded = true;
			session.sequence = 0;
			resetCommandOutput();
			watch(name, 0, true);
		}

		function resume(name) {
			if (session.instance !== name || !session.loaded) {
				load(name);
				return;
			}
			watch(name, session.sequence, false);
		}

		function start(name, command) {
			closeStream();
			api(instancePath(name, "/exec"), {
				method: "POST",
				body: JSON.stringify({ command: command })
			})
				.then(function (data) {
					if (state.selected !== name || state.view !== "instance-commands") {
						return;
					}
					session.instance = name;
					session.loaded = true;
					session.sequence = 0;
					session.running = true;
					apply(name, data.job, true);
					if (data.job.running) {
						watch(name, session.sequence, false);
					}
				})
				.catch(function (error) {
					if (state.selected !== name || error.status === 401) {
						return;
					}
					if (error.status) {
						toastError(error);
						if (state.view === "instance-commands") {
							watch(name, session.sequence, false);
						}
						return;
					}
					if (state.view !== "instance-commands") {
						return;
					}
					session.running = false;
					setRunnerButton();
					appendCommandLine("err", error.message);
				});
		}

		function send(name, text) {
			api(instancePath(name, "/exec/input"), {
				method: "POST",
				body: JSON.stringify({ text: text })
			})
				.then(function () {
					if (state.selected === name) {
						appendCommandLine("in", "> " + text);
					}
				})
				.catch(function (error) {
					if (state.selected === name && error.status !== 401) {
						appendCommandLine("err", error.message);
					}
				});
		}

		function stop(name) {
			api(instancePath(name, "/exec"), { method: "DELETE" }).catch(toastError);
		}

		function submitCommand(event) {
			event.preventDefault();
			var input = $("#command-text");
			if (!input || !state.selected) {
				return;
			}
			if (session.running) {
				var text = input.value;
				if (text === "") {
					return;
				}
				input.value = "";
				send(state.selected, text);
				return;
			}
			var command = input.value.trim();
			if (!command) {
				return;
			}
			input.value = "";
			commandHistory.add(state.selected, command);
			start(state.selected, command);
		}

		function handleCommandKey(event) {
			if (session.running) {
				return;
			}
			commandHistory.navigate(event, state.selected);
		}

		return {
			submit: submitCommand,
			key: handleCommandKey,
			stop: function (name) {
				if (name) {
					stop(name);
				}
			},
			clear: clearCommandOutput,
			syncClears: function (clears) {
				if (!session.loaded || session.instance !== state.selected) {
					return;
				}
				var map = clears || {};
				var cleared = Object.prototype.hasOwnProperty.call(map, state.selected) ? Number(map[state.selected]) || 0 : 0;
				if (cleared !== session.cleared) {
					resetCommandOutput();
					session.sequence = 0;
					session.cleared = cleared;
				}
			},
			updateChrome: updateCommandChrome,
			detach: detach,
			resume: resume
		};
	};
})();
