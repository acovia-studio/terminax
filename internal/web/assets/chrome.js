(function () {
	"use strict";

	var root = document.documentElement;

	function $(selector) {
		return document.querySelector(selector);
	}

	function updateLangButton() {
		var lang = window.terminaxI18n.lang;
		var value = $("#lang-value");
		if (value) {
			value.textContent = lang === "zh-CN" ? "中文" : (lang === "zh-TW" ? "繁中" : "EN");
		}
		var menu = $("#lang-menu");
		if (menu) {
			menu.querySelectorAll("[data-lang]").forEach(function (button) {
				var selected = button.getAttribute("data-lang") === lang;
				button.classList.toggle("selected", selected);
				button.setAttribute("aria-selected", selected ? "true" : "false");
			});
		}
	}

	function toggleLangMenu(open) {
		var menu = $("#lang-menu");
		var button = $("#lang-btn");
		if (!menu || !button) {
			return;
		}
		var next = typeof open === "boolean" ? open : menu.hidden;
		menu.hidden = !next;
		button.setAttribute("aria-expanded", next ? "true" : "false");
	}

	function setLanguage(value) {
		window.terminaxI18n.setLang(value);
		updateLangButton();
		toggleLangMenu(false);
		document.dispatchEvent(new CustomEvent("terminax:lang", { detail: { lang: window.terminaxI18n.lang } }));
	}

	function toggleTheme() {
		var current = root.dataset.theme || (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
		var next = current === "dark" ? "light" : "dark";
		root.dataset.theme = next;
		try {
			window.localStorage.setItem("terminax-theme", next);
		} catch (error) {
			/* ignore */
		}
	}

	function bind() {
		updateLangButton();
		var langButton = $("#lang-btn");
		if (langButton) {
			langButton.addEventListener("click", function (event) {
				event.stopPropagation();
				toggleLangMenu();
			});
		}
		var themeButton = $("#theme-btn");
		if (themeButton) {
			themeButton.addEventListener("click", toggleTheme);
		}
		document.addEventListener("click", function (event) {
			if (!(event.target instanceof Element)) {
				return;
			}
			var option = event.target.closest("[data-lang]");
			if (option) {
				setLanguage(option.getAttribute("data-lang"));
				return;
			}
			if (!event.target.closest(".lang-wrap")) {
				toggleLangMenu(false);
			}
		});
		document.addEventListener("keydown", function (event) {
			if (event.key === "Escape") {
				toggleLangMenu(false);
			}
		});
	}

	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", bind);
	} else {
		bind();
	}
})();
