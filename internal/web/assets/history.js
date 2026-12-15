(function () {
	"use strict";

	var limit = 50;
	var currentUser = "";
	var generation = 0;

	function load(key) {
		try {
			var data = JSON.parse(window.localStorage.getItem(key) || "[]");
			return Array.isArray(data)
				? data.filter(function (item) {
						return typeof item === "string";
					})
				: [];
		} catch (error) {
			return [];
		}
	}

	function save(key, list) {
		try {
			window.localStorage.setItem(key, JSON.stringify(list.slice(-limit)));
		} catch (error) {
			/* ignore */
		}
	}

	function add(key, value) {
		var list = load(key);
		if (list[list.length - 1] !== value) {
			list.push(value);
			save(key, list);
		}
	}

	function browser(key) {
		var index = -1;
		var draft = "";

		function reset() {
			index = -1;
			draft = "";
		}

		function previous(value) {
			var list = load(key);
			if (!list.length) {
				return null;
			}
			if (index === -1) {
				draft = value;
				index = list.length;
			}
			if (index > 0) {
				index -= 1;
			}
			return list[index];
		}

		function next() {
			if (index === -1) {
				return null;
			}
			var list = load(key);
			if (!list.length) {
				reset();
				return null;
			}
			index += 1;
			if (index >= list.length) {
				var restored = draft;
				reset();
				return restored;
			}
			return list[index];
		}

		return {
			reset: reset,
			previous: previous,
			next: next
		};
	}

	function input(prefix) {
		var cachedName = "";
		var cachedBrowser = null;
		var cachedGeneration = generation;

		function key(name) {
			return prefix + encodeURIComponent(currentUser) + ":" + encodeURIComponent(name);
		}

		function forName(name) {
			if (!cachedBrowser || cachedName !== name || cachedGeneration !== generation) {
				cachedName = name;
				cachedGeneration = generation;
				cachedBrowser = browser(key(name));
			}
			return cachedBrowser;
		}

		function navigate(event, name) {
			if (event.key !== "ArrowUp" && event.key !== "ArrowDown") {
				return;
			}
			var target = event.target;
			var history = forName(name);
			var value = event.key === "ArrowUp" ? history.previous(target.value) : history.next();
			if (value === null) {
				return;
			}
			target.value = value;
			event.preventDefault();
			window.requestAnimationFrame(function () {
				target.setSelectionRange(target.value.length, target.value.length);
			});
		}

		return {
			forName: forName,
			reset: function (name) {
				forName(name).reset();
			},
			add: function (name, value) {
				add(key(name), value);
				forName(name).reset();
			},
			navigate: navigate
		};
	}

	window.TerminaxHistory = {
		input: input,
		setUser: function (username) {
			var next = username || "";
			if (next !== currentUser) {
				currentUser = next;
				generation += 1;
			}
		}
	};
})();
