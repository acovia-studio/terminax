(function () {
	"use strict";

	function open(url, listeners) {
		var source = new EventSource(url);
		Object.keys(listeners || {}).forEach(function (name) {
			source.addEventListener(name, function (event) {
				listeners[name](event, source);
			});
		});
		return source;
	}

	function close(source) {
		if (!source) {
			return;
		}
		source.onopen = null;
		source.onerror = null;
		source.close();
	}

	function parse(event) {
		try {
			return JSON.parse(event.data);
		} catch (error) {
			return null;
		}
	}

	window.TerminaxStream = {
		open: open,
		close: close,
		parse: parse
	};
})();
