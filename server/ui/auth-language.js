(() => {
	const storageKey = "mim-devlab-locale";
	const arabic = {
		"Sign in · MIM DevLab": "تسجيل الدخول · MIM DevLab",
		"Signed out · MIM DevLab": "تسجيل الخروج · MIM DevLab",
		"Developer workspace": "مساحة عمل المطورين",
		Appearance: "المظهر",
		System: "حسب الجهاز",
		Light: "فاتح",
		Dark: "داكن",
		"Capture and test messaging workflows in one developer workspace.":
			"استقبل رسائل تطبيقاتك واختبرها في مساحة عمل واحدة للمطورين.",
		"Supported channels": "القنوات المدعومة",
		Email: "البريد الإلكتروني",
		SMS: "الرسائل النصية",
		Webhooks: "إشعارات الويب",
		"Sign in": "تسجيل الدخول",
		"Use your local account to continue.": "استخدم حسابك المحلي للمتابعة.",
		Username: "اسم المستخدم",
		Password: "كلمة المرور",
		"Invalid username or password.": "اسم المستخدم أو كلمة المرور غير صحيحة.",
		"Work within your authorized projects and environments.": "اعمل ضمن المشاريع والبيئات المصرح لك بها.",
		"Signed out": "تم تسجيل الخروج",
		"You have signed out of MIM DevLab.": "تم تسجيل خروجك من المنصة.",
	};
	const normalize = (value) => (value === "ar" ? "ar" : "en");
	let locale = "en";
	try {
		locale = normalize(window.localStorage.getItem(storageKey));
	} catch {
		// Sign-in remains usable when browser storage is unavailable.
	}

	function text(key) {
		return locale === "ar" && Object.prototype.hasOwnProperty.call(arabic, key) ? arabic[key] : key;
	}

	function apply() {
		document.documentElement.lang = locale;
		document.documentElement.dir = locale === "ar" ? "rtl" : "ltr";
		document.querySelectorAll("[data-auth-text]").forEach((element) => {
			element.textContent = text(element.getAttribute("data-auth-text"));
		});
		document.querySelectorAll("[data-auth-label]").forEach((element) => {
			element.setAttribute("aria-label", text(element.getAttribute("data-auth-label")));
		});
		const button = document.querySelector("[data-auth-language]");
		if (button) {
			button.textContent = locale === "ar" ? "English" : "العربية";
			button.lang = locale === "ar" ? "en" : "ar";
			button.setAttribute("aria-label", locale === "ar" ? "Switch to English" : "التبديل إلى العربية");
			button.hidden = false;
		}
	}

	document.addEventListener("DOMContentLoaded", apply);
	document.addEventListener("click", (event) => {
		if (!event.target?.closest?.("[data-auth-language]")) return;
		locale = locale === "ar" ? "en" : "ar";
		try {
			window.localStorage.setItem(storageKey, locale);
		} catch {
			// The selection still applies until this page closes.
		}
		apply();
	});
	window.addEventListener("storage", (event) => {
		if (event.key === storageKey || event.key === null) {
			locale = normalize(event.newValue);
			apply();
		}
	});
	apply();
})();
