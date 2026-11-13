import { ref } from "vue";

const storageKey = "mim-devlab-locale";
const arabic = {
	"Ministry of Industry and Mineral Resources": "وزارة الصناعة والثروة المعدنية",
	"Developer workspace": "مساحة عمل المطورين",
	"Skip to content": "تجاوز إلى المحتوى",
	"Open mailbox menu": "فتح قائمة صندوق الوارد",
	"Main navigation": "التنقل الرئيسي",
	Workspace: "مساحة العمل",
	Capture: "البيانات المستقبلة",
	Projects: "المشاريع",
	Project: "المشروع",
	Inbox: "صندوق الوارد",
	Settings: "الإعدادات",
	"Your projects": "مشاريعك",
	"Open a project to inspect its captured email, SMS and webhooks.":
		"افتح مشروعًا لاستعراض البريد والرسائل النصية وإشعارات الويب المستقبلة.",
	"Workspace settings": "إعدادات مساحة العمل",
	"Find a project": "البحث عن مشروع",
	"No projects yet": "لا توجد مشاريع بعد",
	"Create a group and project in settings, or ask an administrator for access.":
		"أنشئ مجموعة ومشروعًا من الإعدادات، أو اطلب من المدير منحك صلاحية الوصول.",
	"Open settings": "فتح الإعدادات",
	"No projects match your search.": "لا توجد مشاريع تطابق بحثك.",
	"{count} projects": "{count} مشاريع",
	"{count} project": "مشروع واحد",
	"Unable to load projects. Refresh and try again.": "تعذر تحميل المشاريع. حدّث الصفحة وحاول مرة أخرى.",
	"Unable to load projects in this group.": "تعذر تحميل مشاريع هذه المجموعة.",
	"Open inbox": "فتح صندوق الوارد",
	"Manage projects, access and your account.": "أدر المشاريع والصلاحيات وحسابك.",
	"Projects, access and your account in one place.": "المشاريع والصلاحيات وحسابك في مكان واحد.",
	"Projects and environments": "المشاريع والبيئات",
	"Create projects and manage environments, access and credentials.":
		"أنشئ المشاريع وأدر البيئات والصلاحيات وبيانات الاتصال.",
	"Groups and members": "المجموعات والأعضاء",
	"Organize projects and manage group membership.": "نظّم المشاريع وأدر عضوية المجموعات.",
	"View project access, environments and connections.": "اعرض صلاحيات المشروع وبيئاته واتصالاته.",
	"View your groups and their members.": "اعرض مجموعاتك وأعضاءها.",
	Accounts: "الحسابات",
	"Manage local users and passwords.": "أدر المستخدمين المحليين وكلمات المرور.",
	"Change your password.": "غيّر كلمة المرور الخاصة بك.",
	"Instance-wide captures": "البيانات المستقبلة على مستوى النظام",
	"View the instance-wide mailboxes available to administrators.":
		"اعرض صناديق الوارد المتاحة للمديرين على مستوى النظام.",
	"View captures across this open workspace.": "اعرض البيانات المستقبلة في مساحة العمل المفتوحة هذه.",
	"Unable to load settings. Refresh and try again.": "تعذر تحميل الإعدادات. حدّث الصفحة وحاول مرة أخرى.",
	"Unable to load account settings. Refresh and try again.": "تعذر تحميل إعدادات الحساب. حدّث الصفحة وحاول مرة أخرى.",
	"Local accounts are not enabled in this workspace.": "الحسابات المحلية غير مفعّلة في مساحة العمل هذه.",
	"Manage project access, environments and connections.": "أدر صلاحيات المشروع وبيئاته واتصالاته.",
	"Inspect captured activity in your selected environment.": "استعرض البيانات المستقبلة في البيئة المحددة.",
	"No environments available": "لا توجد بيئات متاحة",
	"Select an environment": "اختر بيئة",
	"Manage projects": "إدارة المشاريع",
	"Project settings": "إعدادات المشروع",
	"Current context": "النطاق الحالي",
	Change: "تغيير",
	Done: "تم",
	"This project is unavailable or you no longer have access.":
		"هذا المشروع غير متاح أو لم تعد لديك صلاحية الوصول إليه.",
	"This environment is unavailable or you no longer have access.":
		"هذه البيئة غير متاحة أو لم تعد لديك صلاحية الوصول إليها.",
	Groups: "المجموعات",
	Group: "المجموعة",
	Email: "البريد الإلكتروني",
	SMS: "الرسائل النصية",
	Webhooks: "إشعارات الويب",
	Webhook: "إشعار ويب",
	"Query string": "سلسلة الاستعلام",
	"Content type": "نوع المحتوى",
	"Body size": "حجم المحتوى",
	"Not provided": "غير محدد",
	"{count} byte": "{count} بايت",
	"{count} bytes": "{count} بايت",
	"Request body": "محتوى الطلب",
	"Preview unavailable": "المعاينة غير متاحة",
	"Download body": "تنزيل المحتوى",
	"This body contains bytes that cannot be displayed as text.": "يحتوي هذا المحتوى على بايتات لا يمكن عرضها كنص.",
	"Unable to load the original webhook body.": "تعذر تحميل المحتوى الأصلي لإشعار الويب.",
	"Browser replay cannot send a body with GET or HEAD.":
		"لا يمكن لإعادة الإرسال من المتصفح إرسال محتوى مع GET أو HEAD.",
	"No request body.": "لا يحتوي الطلب على محتوى.",
	"Check a JSON value": "فحص قيمة JSON",
	"Compare a value in this captured body. The check does not contact another service.":
		"قارن قيمة في المحتوى المستقبَل. لا يتصل الفحص بأي خدمة أخرى.",
	"JSON pointer": "مؤشر JSON",
	"Leave empty to check the whole body.": "اتركه فارغًا لفحص المحتوى كاملًا.",
	"Field-name escapes:": "ترميز رموز اسم الحقل:",
	"Expected JSON value": "قيمة JSON المتوقعة",
	"Use JSON syntax: put text in quotes. Numbers and these values need no quotes:":
		"استخدم صيغة JSON: ضع النص بين علامتي اقتباس. لا تحتاج الأرقام والقيم التالية إلى اقتباس:",
	"Check value": "فحص القيمة",
	"Checking…": "جارٍ الفحص…",
	"Value matches.": "القيمة متطابقة.",
	"Value does not match.": "القيمة غير متطابقة.",
	"No value exists at this pointer.": "لا توجد قيمة عند هذا المؤشر.",
	"Enter a valid JSON pointer and expected JSON value.": "أدخل مؤشر JSON وقيمة JSON متوقعة صالحين.",
	"The captured body is not valid or supported JSON.": "المحتوى المستقبَل ليس JSON صالحًا أو مدعومًا.",
	"JSON check is busy. Try again shortly.": "فحص JSON مشغول. حاول مرة أخرى بعد قليل.",
	"Unable to check this webhook. It may no longer be available.": "تعذر فحص هذا الطلب. قد لا يكون متاحًا الآن.",
	"Request headers": "ترويسات الطلب",
	"No request headers.": "لا توجد ترويسات للطلب.",
	Appearance: "المظهر",
	"Appearance: {mode}": "المظهر: {mode}",
	"Change appearance": "تغيير المظهر",
	Light: "فاتح",
	Dark: "داكن",
	System: "حسب الجهاز",
	"Sign out": "تسجيل الخروج",
	"Unable to sign out. Please try again.": "تعذر تسجيل الخروج. حاول مرة أخرى.",
	"About MIM DevLab": "حول MIM DevLab",
	"API documentation": "توثيق واجهة البرمجة",
	"Enable browser notifications": "تفعيل إشعارات المتصفح",
	"Disable mailbox notifications": "إيقاف إشعارات صندوق الوارد",
	"MIM DevLab UI settings": "إعدادات واجهة MIM DevLab",
	Close: "إغلاق",
	"Some settings, errors, sign-in and legacy pages are available in English only.":
		"بعض الإعدادات ورسائل الخطأ وصفحة تسجيل الدخول والصفحات القديمة متاحة باللغة الإنجليزية فقط.",
	"Choose a project and environment to inspect captured activity.": "اختر مشروعًا وبيئة لاستعراض البيانات المستقبلة.",
	"No groups available": "لا توجد مجموعات متاحة",
	"No projects have been shared with you in this group.": "لم تُشارك معك أي مشاريع في هذه المجموعة.",
	"New project": "مشروع جديد",
	"Project name": "اسم المشروع",
	Create: "إنشاء",
	"Captured data and test settings for this project.": "البيانات المستقبلة وإعدادات الاختبار لهذا المشروع.",
	"Your role: {role}": "دورك: {role}",
	"Open workspace": "مساحة عمل مفتوحة",
	"System administrator": "مدير النظام",
	"Project administrator": "مدير المشروع",
	Developer: "مطور",
	Viewer: "مشاهد",
	Administrator: "مدير",
	Environment: "البيئة",
	Environments: "البيئات",
	"Project access and environments": "صلاحيات المشروع والبيئات",
	"New environment": "بيئة جديدة",
	"Environment name": "اسم البيئة",
	"Add environment": "إضافة بيئة",
	"Group members need a separate project role.": "يحتاج أعضاء المجموعة إلى صلاحية منفصلة للوصول إلى المشروع.",
	Remove: "إزالة",
	"Group member": "عضو المجموعة",
	"Select a group member": "اختر عضوًا من المجموعة",
	"Project role": "صلاحية المشروع",
	Grant: "منح الصلاحية",
	"Connect an application or CI": "ربط تطبيق أو نظام تكامل مستمر",
	"View connection guide": "عرض دليل الربط",
	"Available in English": "متاح باللغة الإنجليزية",
	"Environment settings": "إعدادات البيئة",
	"Select a project": "اختر مشروعًا",
	"Choose a project from the list to open its environments and captured data.":
		"اختر مشروعًا من القائمة لفتح بيئاته والبيانات المستقبلة.",
	"Unable to complete this request. Please try again.": "تعذر إكمال الطلب. حاول مرة أخرى.",
	"Remove {subject} from this project?": "هل تريد إزالة {subject} من هذا المشروع؟",
	"Organize projects into groups.": "نظّم المشاريع ضمن مجموعات.",
	"Manage group membership. Project access is granted separately.":
		"أدر عضوية المجموعات. تُمنح صلاحيات المشاريع بشكل منفصل.",
	"Local account settings": "إعدادات الحسابات المحلية",
	"Group name": "اسم المجموعة",
	"Create group": "إنشاء مجموعة",
	"No groups available.": "لا توجد مجموعات متاحة.",
	"Delete group": "حذف المجموعة",
	"Delete the group “{name}”?": "هل تريد حذف المجموعة «{name}»؟",
	"Username or member subject ID": "اسم المستخدم أو معرّف العضو",
	Username: "اسم المستخدم",
	"Member subject ID": "معرّف العضو",
	"Add member": "إضافة عضو",
	"Everyone can access projects in this workspace.": "يمكن للجميع الوصول إلى المشاريع في مساحة العمل هذه.",
	"No members in this group.": "لا يوجد أعضاء في هذه المجموعة.",
	"Remove {subject}": "إزالة {subject}",
	"Select a group": "اختر مجموعة",
	"Choose a group to view its members and access.": "اختر مجموعة لعرض أعضائها وصلاحياتها.",
	"Unable to update groups. Please try again.": "تعذر تحديث المجموعات. حاول مرة أخرى.",
	"Captured data": "البيانات المستقبلة",
	"Environment workspace": "مساحة عمل البيئة",
	Integration: "الربط",
	"Connection instructions for": "إرشادات الربط الخاصة ببيئة",
	"Back to captures": "العودة إلى السجلات",
	"Email view": "عرض البريد الإلكتروني",
	"Email preview": "معاينة البريد الإلكتروني",
	"Email preview area": "منطقة معاينة البريد الإلكتروني",
	"Preview width": "عرض المعاينة",
	Fit: "ملاءمة",
	Tablet: "الجهاز اللوحي",
	Phone: "الهاتف",
	"Browser-width preview only; email clients may render differently. Scroll horizontally if needed.":
		"معاينة لعرض المتصفح فقط؛ قد يختلف العرض في تطبيقات البريد. مرّر أفقيًا عند الحاجة.",
	Preview: "معاينة",
	"Plain text": "النص العادي",
	"HTML source": "مصدر HTML",
	"This text was generated from HTML because no non-empty text version was available.":
		"تم إنشاء هذا النص من HTML لعدم توفر نسخة نصية غير فارغة.",
	"External images, links and forms are disabled in this preview.":
		"الصور الخارجية والروابط والنماذج معطلة في هذه المعاينة.",
	"Loading embedded images…": "جارٍ تحميل الصور المضمنة…",
	"Some embedded images could not be displayed.": "تعذر عرض بعض الصور المضمنة.",
	"This HTML is too large to preview. View the source or download the raw email.":
		"حجم HTML كبير جدًا للمعاينة. اعرض المصدر أو نزّل البريد الأصلي.",
	"Unable to prepare the HTML preview. View the source or download the raw email.":
		"تعذر إعداد معاينة HTML. اعرض المصدر أو نزّل البريد الأصلي.",
	"Live updates on": "التحديثات المباشرة مفعّلة",
	Connecting: "جارٍ الاتصال",
	"New activity · Refresh": "نشاط جديد · تحديث",
	Refresh: "تحديث",
	"Message type": "نوع الرسالة",
	All: "الكل",
	"Test run": "تشغيل اختبار",
	"Search captured data": "البحث في البيانات المستقبلة",
	"Test run correlation ID": "معرّف الربط لتشغيل الاختبار",
	"Search this environment": "البحث في هذه البيئة",
	Search: "بحث",
	"Email search supports filters such as": "يدعم البحث في البريد مرشحات مثل",
	and: "و",
	"Find related captures across channels using their shared correlation ID.":
		"اعثر على البيانات المرتبطة عبر القنوات باستخدام معرّف الربط المشترك.",
	"Enter a test run ID to see its captures.": "أدخل معرّف تشغيل الاختبار لعرض البيانات المرتبطة به.",
	"Enter a search term to search all channels.": "أدخل عبارة للبحث في جميع القنوات.",
	"No matching records.": "لا توجد سجلات مطابقة.",
	"No captured records yet.": "لا توجد بيانات مستقبلة بعد.",
	Previous: "السابق",
	Next: "التالي",
	"Results: {count}": "النتائج: {count}",
	"Showing {shown} of {total} results.": "المعروض: {shown} من أصل {total} نتيجة.",
	"Load more {category} ({count} left)": "عرض المزيد من {category} (المتبقي: {count})",
	"Selected record details": "تفاصيل السجل المحدد",
	"Record selected. Details are available after the list.": "تم تحديد السجل. تظهر التفاصيل بعد القائمة.",
	"(No subject)": "(بلا موضوع)",
	"(No body)": "(بلا محتوى)",
	Unknown: "غير معروف",
	From: "من",
	To: "إلى",
	Cc: "نسخة",
	Bcc: "نسخة مخفية",
	"Reply-To": "الرد إلى",
	"No address available": "لا يتوفر عنوان",
	Attachments: "المرفقات",
	"Embedded files": "الملفات المضمنة",
	"Notification controls are available in English.": "إعدادات الإشعارات متاحة باللغة الإنجليزية.",
	"Download raw email": "تنزيل البريد الأصلي",
	Headers: "الترويسات",
	"HTML check": "فحص HTML",
	"Try again": "حاول مرة أخرى",
	"View headers": "عرض الترويسات",
	"Hide headers": "إخفاء الترويسات",
	"Email headers": "ترويسات البريد الإلكتروني",
	"Filter headers": "تصفية الترويسات",
	"No matching headers.": "لا توجد ترويسات مطابقة.",
	"Loading headers…": "جارٍ تحميل الترويسات…",
	"View addresses": "عرض عناوين الويب",
	"Hide addresses": "إخفاء عناوين الويب",
	"Loading addresses…": "جارٍ تحميل عناوين الويب…",
	"Web addresses": "عناوين الويب",
	"HTTP and HTTPS addresses from text, links, images and stylesheets. Destinations are not contacted.":
		"عناوين HTTP وHTTPS من النص والروابط والصور وملفات التنسيق. لا يتم الاتصال بالوجهات.",
	"Some sources were skipped or the address limit was reached. Download the raw email for the complete content.":
		"تم تجاوز بعض المصادر أو بلوغ الحد الأقصى للعناوين. نزّل البريد الأصلي للمحتوى الكامل.",
	"Filter addresses": "تصفية عناوين الويب",
	"No matching addresses.": "لا توجد عناوين مطابقة.",
	"No web addresses found in the scanned content.": "لم يُعثر على عناوين ويب في المحتوى المفحوص.",
	"Unable to display web addresses.": "تعذر عرض عناوين الويب.",
	"Check HTML": "فحص HTML",
	"Hide HTML check": "إخفاء فحص HTML",
	"Checking HTML…": "جارٍ فحص HTML…",
	"HTML compatibility": "توافق HTML",
	"Estimated from bundled compatibility data; email clients may render differently.":
		"تقدير مستند إلى بيانات التوافق المضمّنة؛ قد يختلف العرض في تطبيقات البريد.",
	Checks: "الفحوصات",
	"HTML elements": "عناصر HTML",
	Supported: "مدعوم",
	"Partially supported": "مدعوم جزئيًا",
	"Not supported": "غير مدعوم",
	"Unknown support": "الدعم غير معروف",
	Unavailable: "غير متاح",
	"Findings: {count}": "النتائج: {count}",
	"No compatibility findings were returned.": "لم يُرجع الفحص أي نتائج للتوافق.",
	"Occurrences: {count}": "عدد مرات الظهور: {count}",
	"Client results": "نتائج تطبيقات البريد",
	"Showing all returned clients.": "تُعرض جميع تطبيقات البريد التي أرجعها الفحص.",
	"Showing clients with partial, no, or unknown support.":
		"تُعرض تطبيقات البريد ذات الدعم الجزئي أو غير المدعومة أو غير المعروفة.",
	"No clients with partial, no, or unknown support were returned.":
		"لم تُرجع النتائج تطبيقات بريد ذات دعم جزئي أو غير مدعومة أو غير معروفة.",
	"Show supported clients ({count})": "عرض تطبيقات البريد المدعومة ({count})",
	"Hide supported clients ({count})": "إخفاء تطبيقات البريد المدعومة ({count})",
	"Note {number}": "ملاحظة {number}",
	Notes: "ملاحظات",
	"Compatibility findings are unavailable. View the raw response for details.":
		"نتائج التوافق غير متاحة. اعرض الاستجابة الأصلية للتفاصيل.",
	"View raw response": "عرض الاستجابة الأصلية",
	Attachment: "مرفق",
	"Find verification code": "البحث عن رمز التحقق",
	"Verification code:": "رمز التحقق:",
	"Show delivery scenario": "عرض سيناريو التسليم",
	"Preview only; displaying this sequence does not send a callback.":
		"معاينة فقط؛ عرض هذا التسلسل لا يرسل طلب استدعاء.",
	"Callback activity": "نشاط طلبات الاستدعاء",
	"View callback activity": "عرض نشاط طلبات الاستدعاء",
	"Refresh callback activity": "تحديث نشاط طلبات الاستدعاء",
	"These are callback requests, not SMS delivery confirmation.":
		"هذه طلبات استدعاء وليست تأكيدًا لتسليم الرسائل النصية.",
	"Loading callback activity…": "جارٍ تحميل نشاط طلبات الاستدعاء…",
	"Unable to load callback activity. Try again.": "تعذر تحميل نشاط طلبات الاستدعاء. حاول مرة أخرى.",
	"No callback activity was recorded. It may not have been requested or enabled, or this message may predate activity reporting.":
		"لم يُسجل نشاط لطلبات الاستدعاء. ربما لم يُطلب أو يُفعّل، أو أُرسلت الرسالة قبل إتاحة تسجيل النشاط.",
	"Waiting to start. A restart can interrupt delivery.": "في انتظار البدء. قد تؤدي إعادة التشغيل إلى توقف التسليم.",
	"Delivery may be in progress or interrupted. Refresh to check.": "قد يكون التسليم جاريًا أو متوقفًا. حدّث للتحقق.",
	"Callback sequence completed; the receiver accepted each recorded event.":
		"اكتمل تسلسل طلبات الاستدعاء؛ قَبِل المستقبِل كل حدث مسجل.",
	"Callback delivery stopped after an error.": "توقف تسليم طلبات الاستدعاء بعد حدوث خطأ.",
	"The callback could not be authorized or checked.": "تعذر التحقق من طلب الاستدعاء أو منحه الصلاحية.",
	"Unknown callback status.": "حالة طلب الاستدعاء غير معروفة.",
	"Updated:": "آخر تحديث:",
	"Attempt {number}": "المحاولة {number}",
	"Accepted by receiver": "قبله المستقبِل",
	"Receiver returned a non-success response": "أعاد المستقبِل استجابة غير ناجحة",
	"Network request failed": "فشل طلب الشبكة",
	"Timed out": "انتهت مهلة الطلب",
	"Authorization or policy check did not pass": "لم ينجح التحقق من الصلاحية أو السياسة",
	"Unknown event": "حدث غير معروف",
	"Unknown outcome": "نتيجة غير معروفة",
	Queued: "في الانتظار",
	Sent: "أُرسل",
	Delivered: "تم التسليم",
	Failed: "فشل",
	Undelivered: "لم يتم التسليم",
	"AI provider": "مزود الذكاء الاصطناعي",
	"Select an approved provider": "اختر مزودًا معتمدًا",
	"AI model": "نموذج الذكاء الاصطناعي",
	"Select an approved model": "اختر نموذجًا معتمدًا",
	Destination: "الوجهة",
	"This sends the email subject and text body (or text extracted from HTML) to the selected provider.":
		"يُرسل موضوع البريد ونصه، أو النص المستخرج من HTML، إلى المزود المحدد.",
	"This sends the SMS body to the selected provider.": "يُرسل نص الرسالة إلى المزود المحدد.",
	"This sends the webhook method, path and body to the selected provider.":
		"تُرسل طريقة طلب الويب ومساره ومحتواه إلى المزود المحدد.",
	"Attachments, webhook headers and query strings are excluded. AI responses may be inaccurate. Test ideas are suggestions and are not run automatically.":
		"لا تُرسل المرفقات أو ترويسات طلب الويب أو معاملات الاستعلام. قد تكون إجابات الذكاء الاصطناعي غير دقيقة. أفكار الاختبار اقتراحات ولا تُنفذ تلقائيًا.",
	"Summarize with AI": "تلخيص بالذكاء الاصطناعي",
	"Suggest test ideas": "اقتراح أفكار للاختبار",
	"Contacting the selected AI service…": "جارٍ الاتصال بخدمة الذكاء الاصطناعي المحددة…",
	"Cancel AI request": "إلغاء طلب الذكاء الاصطناعي",
	"AI request canceled.": "أُلغي طلب الذكاء الاصطناعي.",
	"The provider may keep processing data already sent, even if you cancel.":
		"قد يستمر مزوّد الخدمة في معالجة البيانات المرسلة حتى عند إلغاء الطلب.",
	"AI is busy. Try again shortly.": "خدمة الذكاء الاصطناعي مشغولة. حاول مرة أخرى بعد قليل.",
	"AI summary": "ملخص الذكاء الاصطناعي",
	"Test ideas — review before use": "أفكار للاختبار — راجعها قبل الاستخدام",
	"Delete record": "حذف السجل",
	"Delete this captured record?": "هل تريد حذف هذا السجل؟",
	"Select a record to inspect its content and test details.": "اختر سجلًا لاستعراض محتواه وتفاصيل الاختبار.",
	"Enter a valid test run ID (letters, digits, dots, underscores, hyphens, or colons).":
		"أدخل معرّف تشغيل صالحًا باستخدام الأحرف الإنجليزية أو الأرقام أو النقطة أو الشرطة السفلية أو الشرطة أو النقطتين.",
	"Unable to load captured data.": "تعذر تحميل البيانات المستقبلة.",
	"Unable to load more search results.": "تعذر تحميل المزيد من نتائج البحث.",
	"Unable to load this record.": "تعذر تحميل هذا السجل.",
	"This email has too many parts to preview.": "تحتوي رسالة البريد على أجزاء كثيرة جدًا ولا يمكن معاينتها.",
	"Unable to inspect this email.": "تعذر فحص رسالة البريد.",
	"Unable to get a response from the selected AI service.":
		"تعذر الحصول على استجابة من خدمة الذكاء الاصطناعي المحددة.",
	"Unable to load the delivery scenario.": "تعذر تحميل سيناريو التسليم.",
	"Unable to delete this record.": "تعذر حذف هذا السجل.",
	"More than one verification code was found.": "عُثر على أكثر من رمز تحقق.",
	"This verification code uses unsupported digits.": "يستخدم رمز التحقق أرقامًا غير مدعومة.",
	"This verification code uses an unsupported format. Check the message for the full code.":
		"صيغة رمز التحقق غير مدعومة. راجع الرسالة للاطلاع على الرمز الكامل.",
	"No labeled verification code was found.": "لم يُعثر على رمز تحقق ذي تسمية واضحة.",
	"Unable to retrieve the verification code. Try again.": "تعذر استرداد رمز التحقق. حاول مرة أخرى.",
};

function normalize(value) {
	return value === "ar" ? "ar" : "en";
}

function savedLocale() {
	try {
		return normalize(window.localStorage.getItem(storageKey));
	} catch {
		return "en";
	}
}

export const locale = ref(savedLocale());

function apply(value) {
	locale.value = normalize(value);
	document.documentElement.lang = locale.value;
	document.documentElement.dir = locale.value === "ar" ? "rtl" : "ltr";
}

export function setLocale(value) {
	if (value !== "en" && value !== "ar") return;
	apply(value);
	try {
		window.localStorage.setItem(storageKey, value);
	} catch {
		// The selection still applies until this page closes.
	}
}

export function t(message, values = {}) {
	const translated =
		locale.value === "ar" && Object.prototype.hasOwnProperty.call(arabic, message) ? arabic[message] : message;
	return translated.replace(/\{([A-Za-z]+)\}/g, (match, name) => values[name] ?? match);
}

apply(locale.value);
window.addEventListener("storage", (event) => {
	if (event.key === storageKey || event.key === null) apply(event.newValue);
});
