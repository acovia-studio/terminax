(function () {
	"use strict";
	document.documentElement.classList.add("js");
	try {
		var theme = localStorage.getItem("terminax-theme");
		if (theme === "light" || theme === "dark") {
			document.documentElement.dataset.theme = theme;
		}
	} catch (error) {
		/* ignore */
	}
})();
