import { ref } from "vue";

const storageKey = "mim-devlab-locale";
const arabic = {
	"Email streams": "مسارات البريد الإلكتروني",
	"Email stream": "مسار البريد الإلكتروني",
	"Streams keep recipient lists separate in this environment. SMTP uses the default stream; supported email APIs can choose a named stream. This is local simulation; no email is delivered.":
		"تفصل المسارات قوائم المستلمين في هذه البيئة. يستخدم SMTP المسار الافتراضي؛ ويمكن لواجهات البريد المدعومة اختيار مسار محدد. هذه محاكاة محلية ولا يُسلَّم بريد إلكتروني.",
	"Archived streams keep their recipient lists, but sends to them are rejected. The default stream cannot be archived.":
		"تحتفظ المسارات المؤرشفة بقوائم المستلمين، لكن تُرفض محاولات الإرسال إليها. لا يمكن أرشفة المسار الافتراضي.",
	"Each stream has its own recipient list. SMTP uses the default stream; supported email APIs can select a named stream. Sends to archived streams are rejected.":
		"لكل مسار قائمة مستلمين مستقلة. يستخدم SMTP المسار الافتراضي، ويمكن لواجهات البريد المدعومة تحديد مسار آخر. تُرفض محاولات الإرسال إلى المسارات المؤرشفة.",
	"A listed recipient rejects the whole SMTP transaction after DATA; API responses vary by endpoint.":
		"يرفض وجود مستلم في القائمة معاملة SMTP بالكامل بعد DATA؛ وتختلف استجابات واجهات API بحسب نقطة النهاية.",
	"No suppressed recipients in this stream.": "لا يوجد مستلمون مستبعدون في هذا المسار.",
	"Loading email streams…": "جارٍ تحميل مسارات البريد الإلكتروني…",
	"Unable to load email streams. Try again.": "تعذر تحميل مسارات البريد الإلكتروني. حاول مجددًا.",
	"The stream was saved, but the list could not be loaded. Reload the list.":
		"تم حفظ المسار، لكن تعذر تحميل القائمة. أعد تحميل القائمة.",
	"The list is updated. Select Edit again to review the current stream before saving.":
		"تم تحديث القائمة. اختر تعديل مرة أخرى لمراجعة المسار الحالي قبل الحفظ.",
	"Email stream saved.": "تم حفظ مسار البريد الإلكتروني.",
	"This stream ID already exists or the stream limit was reached. Reload the list before trying again.":
		"معرّف المسار موجود مسبقًا أو تم بلوغ الحد الأقصى للمسارات. أعد تحميل القائمة قبل المحاولة مجددًا.",
	"This stream changed elsewhere. Reload the list and review it before trying again.":
		"تم تغيير هذا المسار من مكان آخر. أعد تحميل القائمة وراجع المسار قبل المحاولة مجددًا.",
	"Check the stream details and try again.": "تحقق من تفاصيل المسار وحاول مجددًا.",
	"Unable to save the stream. Check your access and try again.":
		"تعذر حفظ المسار. تحقق من صلاحية وصولك وحاول مجددًا.",
	"Could not confirm the change. Reload the list and review it before trying again.":
		"تعذر التأكد من التغيير. أعد تحميل القائمة وراجعها قبل المحاولة مجددًا.",
	"Create stream": "إنشاء مسار",
	"Edit stream": "تعديل المسار",
	"Save stream": "حفظ المسار",
	"Stream ID": "معرّف المسار",
	"Stream name": "اسم المسار",
	"Description (optional)": "الوصف (اختياري)",
	"Names and descriptions are measured in UTF-8 bytes; Arabic letters can use more than one byte.":
		"تُقاس الأسماء والأوصاف بالبايت بترميز UTF-8؛ وقد يستخدم الحرف العربي أكثر من بايت واحد.",
	"{count} / 200 UTF-8 bytes": "{count} / 200 بايت بترميز UTF-8",
	"{count} / 1,000 UTF-8 bytes": "{count} / 1,000 بايت بترميز UTF-8",
	"Stream name exceeds 200 UTF-8 bytes.": "يتجاوز اسم المسار 200 بايت بترميز UTF-8.",
	"Description exceeds 1,000 UTF-8 bytes.": "يتجاوز الوصف 1,000 بايت بترميز UTF-8.",
	"Discard unsaved stream changes?": "هل تريد تجاهل تغييرات المسار غير المحفوظة؟",
	"Wait for the current change to finish before switching.": "انتظر حتى يكتمل التغيير الحالي قبل الانتقال.",
	"The last change may have been saved. Leave before reviewing it and discard any unsaved stream changes?":
		"قد يكون التغيير الأخير قد حُفظ. هل تريد المغادرة قبل مراجعته وتجاهل أي تغييرات غير محفوظة على المسار؟",
	"The recipient list was reloaded. Review it before trying again.":
		"تمت إعادة تحميل قائمة المستلمين. راجعها قبل المحاولة مجددًا.",
	"Reload the recipient list before changing streams.": "أعد تحميل قائمة المستلمين قبل تغيير المسارات.",
	"Start with an English letter. Use up to 30 English letters, numbers, periods, hyphens or underscores. The ID cannot be changed later.":
		"ابدأ بحرف إنجليزي. استخدم حتى 30 حرفًا إنجليزيًا أو رقمًا أو نقطة أو شرطة أو شرطة سفلية. لا يمكن تغيير المعرّف لاحقًا.",
	Default: "افتراضي",
	Archived: "مؤرشف",
	Archive: "أرشفة",
	Restore: "استعادة",
	"Edit {name}": "تعديل {name}",
	"Archive {name}": "أرشفة {name}",
	"Restore {name}": "استعادة {name}",
	"Suppressed recipients": "المستلمون المستبعدون",
	"The list applies to scoped SMTP and supported email APIs. A listed recipient rejects the whole SMTP transaction after DATA; API responses vary by endpoint.":
		"تسري القائمة على SMTP المخصص للبيئة وواجهات البريد المدعومة. يرفض وجود مستلم في القائمة معاملة SMTP بالكامل بعد DATA؛ وتختلف استجابات واجهات API بحسب نقطة النهاية.",
	"Scheduled sends are checked at submission. Queued messages, validation-only requests and standalone sends are unaffected. Supported clients can explicitly bypass the list. This local simulation may differ from real services.":
		"تُفحص الرسائل المجدولة عند الإرسال. لا تتأثر الرسائل الموجودة في قائمة الانتظار وطلبات التحقق فقط والإرسال في الوضع المستقل. يمكن للعملاء المدعومين تجاوز القائمة صراحةً. قد تختلف المحاكاة المحلية عن الخدمات الحقيقية.",
	"Loading suppressed recipients…": "جارٍ تحميل المستلمين المستبعدين…",
	"Saving changes…": "جارٍ حفظ التغييرات…",
	"Email address": "عنوان البريد الإلكتروني",
	"Unable to load suppressed recipients. Try again.": "تعذر تحميل المستلمين المستبعدين. حاول مجددًا.",
	"The change was saved, but the list could not be loaded. Reload the list.":
		"تم حفظ التغيير، لكن تعذر تحميل القائمة. أعد تحميل القائمة.",
	"Recipient removed from the list.": "تمت إزالة المستلم من القائمة.",
	"Recipient added to the list.": "تمت إضافة المستلم إلى القائمة.",
	"Check the email address and try again.": "تحقق من عنوان البريد الإلكتروني وحاول مجددًا.",
	"Could not confirm the change. Reload the list before trying again.":
		"تعذر التأكد من التغيير. أعد تحميل القائمة قبل المحاولة مجددًا.",
	"Reload list": "إعادة تحميل القائمة",
	"Add recipient": "إضافة مستلم",
	"Search recipients": "البحث عن المستلمين",
	"No suppressed recipients in this environment.": "لا يوجد مستلمون مستبعدون في هذه البيئة.",
	"No recipients match your search.": "لا يوجد مستلمون يطابقون البحث.",
	"Remove {email}": "إزالة {email}",
	"Create local copy": "إنشاء نسخة محلية",
	"This creates another capture in this environment. The original body, headers and Message-ID remain unchanged and may contain previous recipients or codes.":
		"ينشئ هذا سجلًا آخر في هذه البيئة. يظل محتوى الرسالة الأصلية وترويساتها ومعرّف الرسالة كما هي، وقد تتضمن مستلمين أو رموزًا سابقة.",
	"No email, HTTP callback or Web Push notification is sent. A copy does not satisfy correlation assertions.":
		"لا تُرسل رسالة بريد أو طلب استدعاء HTTP أو إشعار Web Push. ولا تحقق النسخة تأكيدات ربط الاختبار.",
	"New local envelope recipients, one per line": "مستلمو الغلاف المحلي الجدد، عنوان واحد في كل سطر",
	"New local envelope recipients": "مستلمو الغلاف المحلي الجدد",
	"The original recipient information remains unchanged in this copy.":
		"تبقى معلومات المستلمين الأصلية دون تغيير في هذه النسخة.",
	"Create copy": "إنشاء النسخة",
	"Creating copy…": "جارٍ إنشاء النسخة…",
	"Enter at least one envelope recipient.": "أدخل مستلم غلاف واحدًا على الأقل.",
	"Check the envelope recipients and try again.": "تحقق من مستلمي الغلاف وحاول مرة أخرى.",
	"This email or your access is no longer available.": "لم تعد هذه الرسالة أو صلاحية الوصول إليها متاحة.",
	"This request or email is too large to copy.": "الطلب أو الرسالة أكبر من الحد المسموح للنسخ.",
	"This email changed before the copy was created. Refresh the inbox and try again.":
		"تغيرت الرسالة قبل إنشاء النسخة. حدّث صندوق الوارد وحاول مرة أخرى.",
	"Could not confirm the copy. Check the inbox before trying again; another attempt creates another copy.":
		"تعذر التأكد من إنشاء النسخة. تحقق من صندوق الوارد قبل المحاولة مجددًا؛ تنشئ كل محاولة أخرى نسخة إضافية.",
	"An interrupted copy request may have completed. Check this environment's inbox before trying again; another attempt creates another copy.":
		"قد يكون طلب النسخ الذي انقطع قد اكتمل. تحقق من صندوق الوارد في هذه البيئة قبل المحاولة مجددًا؛ تنشئ كل محاولة أخرى نسخة إضافية.",
	"I checked the inbox": "تحققت من صندوق الوارد",
	"Local copy created. The new capture is open.": "تم إنشاء النسخة المحلية وفتح السجل الجديد.",
	"Local copy created, but its details could not be opened. Refresh the inbox to find it.":
		"تم إنشاء النسخة المحلية، لكن تعذر فتح تفاصيلها. حدّث صندوق الوارد للعثور عليها.",
	"Simulate email events": "محاكاة أحداث البريد الإلكتروني",
	"Send simulated events to an approved receiver. The chosen recipient is included; application event metadata may be included. The email body and attachments are not sent automatically.":
		"أرسل أحداثًا محاكاة إلى مستقبل معتمد. يتضمن الحدث المستلم المحدد؛ وقد يتضمن بيانات الحدث من التطبيق. لا يُرسل محتوى الرسالة ومرفقاتها تلقائيًا.",
	"Device and location details are simulated. This does not change the suppression list or confirm delivery.":
		"تفاصيل الجهاز والموقع محاكاة. لا تغيّر هذه العملية قائمة الاستبعاد ولا تؤكد التسليم.",
	"Recipient for this simulation": "المستلم لهذه المحاكاة",
	"Event format": "صيغة الحدث",
	"Event array": "مصفوفة أحداث",
	"Single event object": "كائن حدث واحد",
	"The single-object event is unsigned. It may include the captured sender, subject, one tag and application metadata.":
		"حدث الكائن الواحد غير موقّع. قد يتضمن المرسل والموضوع وعلامة واحدة وبيانات التطبيق المحفوظة.",
	"Test link (optional)": "رابط الاختبار (اختياري)",
	"Use an HTTP or HTTPS link, or leave blank for a sample. The approved receiver gets the link; DevLab does not open it.":
		"استخدم رابط HTTP أو HTTPS، أو اتركه فارغًا لاستخدام رابط تجريبي. يتلقى المستقبل المعتمد الرابط؛ لا يفتحه DevLab.",
	"Delivery scenario": "سيناريو التسليم",
	Blocked: "حُظرت الرسالة",
	"Check the recipient, scenario and test link, then try again.":
		"تحقق من المستلم والسيناريو ورابط الاختبار، ثم حاول مجددًا.",
	"This receiver is not approved for email events in this environment.":
		"هذا المستقبل غير معتمد لأحداث البريد الإلكتروني في هذه البيئة.",
	"This email changed before the simulation was queued. Refresh it and try again.":
		"تغيرت هذه الرسالة قبل إضافة المحاكاة إلى قائمة الانتظار. حدّثها وحاول مجددًا.",
	"The captured email cannot be used for this simulation.": "لا يمكن استخدام الرسالة المحفوظة لهذه المحاكاة.",
	"Email event simulation is unavailable. Check the receiver policy and try again.":
		"محاكاة أحداث البريد الإلكتروني غير متاحة. تحقق من سياسة المستقبل وحاول مجددًا.",
	Schedule: "الجدولة",
	"Scheduled SMS": "رسالة نصية مجدولة",
	"Canceled scheduled SMS": "رسالة نصية مجدولة ملغاة",
	"Scheduled SMS stopped": "توقفت محاكاة الرسالة المجدولة",
	"Simulated SMS released": "تم إصدار الرسالة النصية المحاكية",
	"Schedule status unavailable": "حالة الجدولة غير متاحة",
	"Scheduled time": "الوقت المجدول",
	"Waiting for scheduled release": "بانتظار إصدار الرسالة المجدولة",
	"In simulated SMS queue": "في قائمة انتظار الرسائل المحاكاة",
	"Released from simulated SMS queue": "غادرت قائمة انتظار الرسائل المحاكاة",
	"Expired in simulated SMS queue": "انتهت صلاحية الرسالة في قائمة الانتظار المحاكاة",
	"Simulated SMS queue canceled": "أُلغيت الرسالة في قائمة الانتظار المحاكاة",
	"Simulated SMS queue stopped": "توقفت الرسالة في قائمة الانتظار المحاكاة",
	"SMS queue status unavailable": "حالة قائمة انتظار الرسائل غير متاحة",
	"SMS queue": "قائمة انتظار الرسائل النصية",
	"Queue validity: {seconds} seconds": "مدة صلاحية قائمة الانتظار: {seconds} ثانية",
	"Queue entered:": "دخول قائمة الانتظار:",
	"Queue expiry:": "انتهاء صلاحية قائمة الانتظار:",
	"Queue resolved:": "انتهاء معالجة قائمة الانتظار:",
	"Error code: {code}": "رمز الخطأ: {code}",
	"Simulated SMS queue": "قائمة انتظار الرسائل النصية المحاكاة",
	"These test settings apply only to new SMS messages. A hold longer than the validity period can simulate queue expiry. No SMS is sent.":
		"تسري إعدادات الاختبار هذه على الرسائل النصية الجديدة فقط. يمكن أن يؤدي احتجاز الرسالة لمدة أطول من صلاحيتها إلى محاكاة انتهاء صلاحيتها في قائمة الانتظار. لا تُرسل أي رسالة نصية.",
	"Ask a workspace administrator to manage SMS queue settings.":
		"اطلب من مسؤول مساحة العمل إدارة إعدادات قائمة انتظار الرسائل النصية.",
	"Loading SMS queue settings…": "جارٍ تحميل إعدادات قائمة انتظار الرسائل النصية…",
	"Simulated SMS queue hold (seconds)": "مدة احتجاز الرسائل في قائمة الانتظار المحاكاة (بالثواني)",
	"Use 0 for no hold. The hold applies to new messages with a validity period.":
		"استخدم 0 لعدم الاحتجاز. تسري مدة الاحتجاز على الرسائل الجديدة التي لها مدة صلاحية.",
	"Default validity period (seconds)": "مدة الصلاحية الافتراضية (بالثواني)",
	"Use 0 to leave messages without a validity period unchanged. An explicit period takes precedence.":
		"استخدم 0 لترك الرسائل التي لا تتضمن مدة صلاحية دون تغيير. للمدة المحددة في الرسالة الأولوية.",
	"Save queue settings": "حفظ إعدادات قائمة الانتظار",
	"SMS queue settings saved for new messages.": "حُفظت إعدادات قائمة الانتظار للرسائل الجديدة.",
	"Unable to load SMS queue settings. Check access and try again.":
		"تعذر تحميل إعدادات قائمة انتظار الرسائل النصية. تحقق من صلاحيات الوصول وحاول مجددًا.",
	"Enter a whole number from 0 to 36,000 seconds for each setting.":
		"أدخل عددًا صحيحًا من 0 إلى 36,000 ثانية لكل إعداد.",
	"SMS queue settings changed elsewhere. Reload before saving.":
		"تغيرت إعدادات قائمة انتظار الرسائل في مكان آخر. أعد تحميلها قبل الحفظ.",
	"Could not confirm the SMS queue settings. Reload before saving.":
		"تعذر تأكيد إعدادات قائمة انتظار الرسائل. أعد تحميلها قبل الحفظ.",
	"An interrupted SMS queue save may have been applied. Reload saved settings before saving.":
		"قد يكون حُفظ تغيير إعدادات قائمة انتظار الرسائل الذي انقطع. أعد تحميل الإعدادات المحفوظة قبل الحفظ.",
	"Settings reloaded. An earlier save may still finish; reload again if another change is reported.":
		"أُعيد تحميل الإعدادات. قد تكتمل عملية حفظ سابقة؛ أعد التحميل إذا ظهر تغيير آخر.",
	"Wait for the SMS queue settings save to finish before leaving.":
		"انتظر اكتمال حفظ إعدادات قائمة انتظار الرسائل قبل المغادرة.",
	"The SMS queue settings save may have been applied. Leave before reviewing it?":
		"قد يكون حُفظ تغيير إعدادات قائمة انتظار الرسائل. هل تريد المغادرة قبل مراجعته؟",
	"Discard unsaved SMS queue settings?": "هل تريد تجاهل إعدادات قائمة انتظار الرسائل غير المحفوظة؟",
	"Simulate SMS status": "محاكاة حالة الرسائل النصية",
	"Receipt time (UTC, optional)": "وقت تقرير التسليم (UTC، اختياري)",
	"Use a synthetic UTC time for the delivery receipt sent to your test receiver.":
		"استخدم وقتًا تجريبيًا بالتوقيت العالمي لتقرير التسليم المرسل إلى جهة الاستقبال الاختبارية.",
	"Check the account, scenario and receipt time, then try again.":
		"تحقق من الحساب والسيناريو ووقت تقرير التسليم، ثم حاول مجددًا.",
	"Send simulated status events to an approved receiver. The message ID, account and phone numbers are included; no SMS is sent.":
		"أرسل أحداث حالة محاكاة إلى مستقبل معتمد. تتضمن الأحداث معرّف الرسالة والحساب وأرقام الهاتف؛ لا تُرسل رسالة نصية.",
	"This does not change the capture's status. The configured simulator key signs events when set.":
		"لا يغيّر هذا حالة الرسالة المحفوظة. تُوقَّع الأحداث بمفتاح المحاكاة عند ضبطه.",
	"Unreachable handset": "جهاز المستلم غير متاح",
	"Unknown handset": "جهاز المستلم غير معروف",
	"Landline or unreachable carrier": "هاتف ثابت أو شبكة غير متاحة",
	"Sent without delivery confirmation": "أُرسلت دون تأكيد التسليم",
	"Check the account and scenario, then try again.": "تحقق من الحساب والسيناريو، ثم حاول مجددًا.",
	"This receiver is not approved for SMS status events in this environment.":
		"هذا المستقبل غير معتمد لأحداث حالة الرسائل في هذه البيئة.",
	"A callback is already in progress for this message. Check activity and try again when it finishes.":
		"يوجد طلب استدعاء جارٍ لهذه الرسالة. تحقق من النشاط وحاول مجددًا بعد اكتماله.",
	"SMS status simulation is unavailable. Check the receiver policy and try again.":
		"محاكاة حالة الرسائل غير متاحة. تحقق من سياسة المستقبل وحاول مجددًا.",
	"Previous callback sequences": "تسلسلات الاستدعاء السابقة",
	"The latest 20 previous sequences are retained with this capture.": "تُحفظ آخر 20 تسلسلًا سابقًا مع هذه الرسالة.",
	"Recipient action feedback": "إفادة إجراء المستلم",
	"Reported confirmed": "تم الإبلاغ عن التأكيد",
	"Awaiting confirmation": "بانتظار التأكيد",
	"Reported by the test application; no delivery or user action is verified.":
		"أبلغ تطبيق الاختبار عن الحالة؛ لم يتم التحقق من التسليم أو إجراء المستخدم.",
	"Check email addresses": "التحقق من عناوين البريد الإلكتروني",
	"Checks email header format locally, including names. It does not contact domains or verify whether a mailbox exists or can receive email.":
		"يتحقق من صيغة ترويسة البريد محليًا، بما في ذلك الأسماء. لا يتصل بالنطاقات ولا يتحقق من وجود صندوق البريد أو قدرته على استقبال الرسائل.",
	"Email addresses, one per line": "عناوين البريد الإلكتروني، عنوان في كل سطر",
	"Enter between 1 and 100 addresses, one per line.": "أدخل من عنوان واحد إلى 100 عنوان، عنوانًا في كل سطر.",
	"Check the address lengths and try again. Each address can be up to 1,024 bytes.":
		"تحقق من طول العناوين وحاول مجددًا. الحد الأقصى لكل عنوان هو ١٬٠٢٤ بايت.",
	"Unable to check addresses. Try again.": "تعذر التحقق من العناوين. حاول مجددًا.",
	"Check addresses": "تحقق من العناوين",
	"Format results": "نتائج فحص الصيغة",
	"Format recognized": "الصيغة معروفة",
	"Format not recognized": "الصيغة غير معروفة",
	"Replay receivers": "مستقبلات إعادة الإرسال",
	"Incoming email receivers": "مستقبلات البريد الوارد",
	"Incoming SMS receivers": "مستقبلات الرسائل النصية الواردة",
	"SMS status receivers": "مستقبلات حالة الرسائل النصية",
	"Email event receivers": "مستقبلات أحداث البريد الإلكتروني",
	"Replays can send captured request bodies and selected headers.":
		"يمكن لإعادة الإرسال نقل محتوى الطلبات المحفوظة والترويسات المحددة.",
	"Incoming email simulations send the selected email, including headers and attachments.":
		"ترسل محاكاة البريد الوارد الرسالة المحددة، بما فيها الترويسات والمرفقات.",
	"Incoming SMS simulations send the message body and phone numbers.":
		"ترسل محاكاة الرسائل الواردة محتوى الرسالة وأرقام الهاتف.",
	"Status callbacks send message IDs and phone numbers, but not the message body.":
		"ترسل إشعارات الحالة معرّفات الرسائل وأرقام الهاتف دون محتوى الرسالة.",
	"Approved receivers get events for supported captures, including recipient addresses and event details, but not email bodies or attachments.":
		"تتلقى المستقبلات المعتمدة أحداث الرسائل المدعومة، بما فيها عناوين المستلمين وتفاصيل الحدث، دون محتوى الرسائل أو مرفقاتها.",
	"For simulated status events, send form fields to:": "لاستقبال أحداث الحالة المحاكاة، أرسل حقول النموذج إلى:",
	"Include the approved receiver URL as StatusCallback along with the message fields.":
		"أدرج رابط المستقبل المعتمد في حقل StatusCallback مع حقول الرسالة.",
	"No credentials are required for this endpoint. Use the environment header shown above.":
		"لا تتطلب نقطة النهاية هذه بيانات اعتماد. استخدم ترويسة البيئة الموضحة أعلاه.",
	"Use HTTP Basic authentication. The username must match the account ID in the path; use an environment-scoped developer credential as the password.":
		"استخدم مصادقة HTTP Basic. يجب أن يطابق اسم المستخدم معرّف الحساب في المسار؛ واستخدم بيانات اعتماد مطور مخصّصة للبيئة ككلمة مرور.",
	"Approve the exact receiver URL and its IP ranges for this environment. Saving does not contact it.":
		"اعتمد رابط المستقبل ونطاقات عناوينه لهذه البيئة. لا يتصل الحفظ بالمستقبل.",
	"Loading receiver settings…": "جارٍ تحميل إعدادات المستقبلات…",
	"Unable to load receiver settings. Try again.": "تعذر تحميل إعدادات المستقبلات. حاول مجددًا.",
	"Receiver settings saved. The receiver has not been contacted.": "تم حفظ إعدادات المستقبلات دون الاتصال بالمستقبل.",
	"Receiver settings changed elsewhere. Reload before trying again.":
		"تغيرت إعدادات المستقبلات في مكان آخر. أعد تحميلها قبل المحاولة.",
	"Check the receiver URL and IP ranges, then try again.":
		"تحقّق من رابط المستقبل ونطاقات عناوين IP، ثم حاول مجددًا.",
	"Unable to save receiver settings. Reload before trying again.":
		"تعذر حفظ إعدادات المستقبلات. أعد تحميلها قبل المحاولة.",
	"These receivers are managed in server configuration.": "تُدار هذه المستقبلات في إعدادات الخادم.",
	"No receivers approved yet.": "لم تُعتمد أي مستقبلات بعد.",
	"The limit is 100 receivers per environment.": "الحد الأقصى هو 100 مستقبل لكل بيئة.",
	"Edit receiver {url}": "تعديل المستقبل {url}",
	"Remove receiver {url}": "إزالة المستقبل {url}",
	"Add receiver": "إضافة مستقبل",
	"Edit receiver": "تعديل المستقبل",
	"Save receiver": "حفظ المستقبل",
	"Allowed IP ranges (CIDR)": "نطاقات عناوين IP المسموحة (CIDR)",
	"Separate ranges with commas. All resolved addresses must be allowed.":
		"افصل النطاقات بفواصل. يجب السماح بجميع العناوين الناتجة عن تحليل الاسم.",
	"Remove this receiver? New requests to it will be blocked.":
		"هل تريد إزالة هذا المستقبل؟ ستُمنع الطلبات الجديدة إليه.",
	"A workspace administrator can approve receivers for webhook replay.":
		"يمكن لمسؤول مساحة العمل اعتماد مستقبلات لإعادة إرسال طلبات الويب هوك.",
	"To replay captured webhooks, configure an approved receiver in DevLab's server settings.":
		"لإعادة إرسال طلبات الويب هوك المحفوظة، اضبط مستقبلًا معتمدًا في إعدادات خادم DevLab.",
	"Replay request": "إعادة إرسال الطلب",
	"Replaying…": "جارٍ إعادة الإرسال…",
	"Send the captured method, content type and body to an approved receiver. The original path and query are not added.":
		"أرسل طريقة الطلب ونوع المحتوى ومحتواه إلى مستقبل معتمد. لا يُضاف المسار الأصلي أو معاملات الاستعلام.",
	"Include captured headers": "تضمين ترويسات الطلب المحفوظة",
	"Authorization, cookies and connection headers are excluded. Other headers may contain secrets.":
		"تُستبعد ترويسات التفويض وملفات الارتباط والاتصال. قد تحتوي الترويسات الأخرى على معلومات سرية.",
	"Receiver response: HTTP {status}.": "استجابة المستقبل: HTTP {status}.",
	"This receiver is not approved for webhook replay in this environment.":
		"لم يُعتمد هذا المستقبل لإعادة إرسال طلبات الويب هوك في هذه البيئة.",
	"This captured request cannot be replayed.": "لا يمكن إعادة إرسال هذا الطلب المحفوظ.",
	"Could not confirm the replay. Check the receiver before trying again.":
		"تعذر تأكيد إعادة الإرسال. تحقّق من المستقبل قبل إعادة المحاولة.",
	"Clear message body": "مسح محتوى الرسالة",
	"Clear this message body? The record will remain. Previously saved copies are not changed.":
		"هل تريد مسح محتوى الرسالة؟ سيبقى السجل، ولن تتغير النسخ المحفوظة مسبقًا.",
	"Message body cleared.": "تم مسح محتوى الرسالة.",
	"Media links could not be refreshed.": "تعذّر تحديث روابط الوسائط.",
	"Media counts could not be refreshed.": "تعذّر تحديث أعداد الوسائط.",
	"The update could not be confirmed. Refresh before trying again.":
		"تعذر تأكيد التحديث. حدّث الصفحة قبل إعادة المحاولة.",
	"Simulate incoming email": "محاكاة بريد إلكتروني وارد",
	"Incoming email": "بريد إلكتروني وارد",
	"Send this email's headers, body and attachments to an approved application receiver. No email is sent.":
		"أرسل ترويسات هذه الرسالة ومحتواها ومرفقاتها إلى مستقبل معتمد في تطبيقك، دون إرسال بريد إلكتروني فعلي.",
	"Original recipient": "المستلم الأصلي",
	"Check the recipient and email contents, then try again.": "تحقّق من المستلم ومحتوى الرسالة، ثم حاول مرة أخرى.",
	"This receiver is not approved for incoming email in this environment.":
		"لم يُعتمد هذا المستقبل للبريد الإلكتروني الوارد في هذه البيئة.",
	"This email is too large to simulate.": "حجم هذه الرسالة أكبر من الحد المسموح للمحاكاة.",
	"Incoming email simulation is unavailable. Check the receiver policy and try again.":
		"محاكاة البريد الإلكتروني الوارد غير متاحة. تحقّق من سياسة المستقبل وحاول مجددًا.",
	"Could not confirm the simulation. Check callback activity before trying again.":
		"تعذر تأكيد المحاكاة. تحقّق من نشاط الاستدعاء قبل إعادة المحاولة.",
	"To test incoming email, an administrator must separately approve your application receiver. Then open a captured email and use the simulation action.":
		"لاختبار البريد الإلكتروني الوارد، يجب أن يعتمد المدير مستقبل تطبيقك بشكل منفصل. ثم افتح رسالة محفوظة واستخدم إجراء المحاكاة.",
	"Simulate incoming SMS": "محاكاة رسالة نصية واردة",
	"Simulated incoming SMS": "رسالة نصية واردة محاكية",
	"Media URLs are sent to the receiver. DevLab does not fetch or verify media.":
		"تُرسل روابط الوسائط إلى المستقبل. لا يجلب DevLab الوسائط ولا يتحقق منها.",
	"Media {number}": "الوسائط {number}",
	"Media URL": "رابط الوسائط",
	"Remove media {number}": "إزالة الوسائط {number}",
	"Add media URL": "إضافة رابط وسائط",
	"Send a simulated incoming message to an approved application receiver. No SMS is sent.":
		"أرسل رسالة واردة محاكية إلى مستقبل معتمد في تطبيقك، دون إرسال رسالة نصية فعلية.",
	Sender: "المرسل",
	Recipient: "المستلم",
	Message: "الرسالة",
	"Account ID": "معرّف الحساب",
	"Approved receiver URL": "رابط المستقبل المعتمد",
	"{count} of 1600 characters": "{count} من 1600 حرف",
	"Queue simulation": "إضافة المحاكاة إلى قائمة الانتظار",
	"Queuing…": "جارٍ الإضافة إلى قائمة الانتظار…",
	"Simulation queued. Check callback activity for the receiver's response.":
		"أُضيفت المحاكاة إلى قائمة الانتظار. تحقّق من نشاط الاستدعاء لمعرفة استجابة المستقبل.",
	"Check the message details and try again.": "تحقّق من تفاصيل الرسالة وحاول مرة أخرى.",
	"This receiver is not approved for incoming SMS in this environment.":
		"لم يُعتمد هذا المستقبل للرسائل النصية الواردة في هذه البيئة.",
	"Incoming SMS simulation is unavailable. Check the receiver policy and try again.":
		"محاكاة الرسائل النصية الواردة غير متاحة. تحقّق من سياسة المستقبل وحاول مجددًا.",
	"Could not confirm the simulation. Check the inbox before trying again.":
		"تعذر تأكيد المحاكاة. تحقّق من صندوق الوارد قبل إعادة المحاولة.",
	Received: "تم الاستلام",
	"To test incoming SMS, an administrator must separately approve your application receiver. Then use the simulation action in the SMS inbox.":
		"لاختبار الرسائل النصية الواردة، يجب أن يعتمد المدير مستقبل تطبيقك بشكل منفصل. ثم استخدم إجراء المحاكاة في صندوق الرسائل النصية.",
	"Scheduled emails": "الرسائل المجدولة",
	"Back to Email": "العودة إلى البريد",
	"Back to SMS": "العودة إلى الرسائل النصية",
	"Back to Webhooks": "العودة إلى إشعارات الويب",
	"Back to Test run": "العودة إلى تشغيل الاختبار",
	"Inspect and manage scheduled email sends.": "افحص وأدر عمليات إرسال البريد المجدولة.",
	"Browse saved API request collections.": "تصفح مجموعات طلبات واجهة البرمجة المحفوظة.",
	"Edit email templates for this environment.": "عدّل قوالب البريد لهذه البيئة.",
	"Validate email addresses for this environment.": "تحقق من عناوين البريد لهذه البيئة.",
	"Email workspace": "مساحة البريد الإلكتروني",
	"These test messages will appear in the inbox at their scheduled time. No email is delivered.":
		"ستظهر رسائل الاختبار هذه في البريد الوارد في وقتها المحدد، ولن تُرسل إلى المستلمين.",
	"Unable to load scheduled emails. Try again.": "تعذر تحميل الرسائل المجدولة. حاول مرة أخرى.",
	"This email is no longer pending. Refresh the list.": "لم تعد هذه الرسالة معلّقة. حدّث القائمة.",
	"Cancellation could not be confirmed. Refresh the list before retrying.":
		"تعذر تأكيد الإلغاء. حدّث القائمة قبل إعادة المحاولة.",
	"Scheduled email canceled.": "أُلغيت الرسالة المجدولة.",
	"Loading scheduled emails…": "جارٍ تحميل الرسائل المجدولة…",
	"No scheduled emails": "لا توجد رسائل مجدولة",
	"Messages sent with a future capture time will appear here until they are captured or canceled.":
		"ستظهر الرسائل ذات وقت الالتقاط المستقبلي هنا حتى تُلتقط أو تُلغى.",
	"Times use your device’s time zone.": "تُعرض الأوقات وفق المنطقة الزمنية لجهازك.",
	"Time unavailable": "الوقت غير متاح",
	"Untitled email": "رسالة بلا عنوان",
	"Messages: {count}": "عدد الرسائل: {count}",
	"Capture failed. Retrying.": "تعذّر الالتقاط. ستُعاد المحاولة.",
	"Waiting for scheduled time": "بانتظار الموعد المحدد",
	"Pause or cancel at least 10 minutes before the next scheduled time. Paused work is held until resumed and expires 72 hours after its scheduled time.":
		"أوقف الدفعة مؤقتًا أو ألغها قبل أقرب موعد مجدول بعشر دقائق على الأقل. تبقى الرسائل الموقوفة حتى استئنافها وتنتهي صلاحيتها بعد 72 ساعة من وقتها المجدول.",
	"Canceled work remains queued until its scheduled time, then is discarded. You can undo cancellation before then.":
		"تبقى الرسائل الملغاة في قائمة الانتظار حتى موعدها المجدول ثم تُستبعد. يمكنك التراجع عن الإلغاء قبل ذلك.",
	"Scheduled batch": "دفعة مجدولة",
	"Scheduled entries: {count}": "العناصر المجدولة: {count}",
	"Batch waiting": "الدفعة بانتظار الموعد",
	"Batch paused": "الدفعة متوقفة مؤقتًا",
	"Batch canceled": "الدفعة ملغاة",
	"Batch status unavailable": "حالة الدفعة غير متاحة",
	"Cancel this entire batch?": "هل تريد إلغاء هذه الدفعة بالكامل؟",
	"Cancel batch": "إلغاء الدفعة",
	Pause: "إيقاف مؤقت",
	Resume: "استئناف",
	"Undo cancellation": "التراجع عن الإلغاء",
	"Pause batch: {id}": "إيقاف الدفعة مؤقتًا: {id}",
	"Resume batch: {id}": "استئناف الدفعة: {id}",
	"Undo cancellation for batch: {id}": "التراجع عن إلغاء الدفعة: {id}",
	"Cancel batch: {id}": "إلغاء الدفعة: {id}",
	"Batch paused.": "أُوقفت الدفعة مؤقتًا.",
	"Batch resumed.": "استُؤنفت الدفعة.",
	"Batch cancellation scheduled.": "جُدول إلغاء الدفعة.",
	"Batch cancellation undone.": "تم التراجع عن إلغاء الدفعة.",
	"This batch changed or can no longer be modified. Refresh the list.":
		"تغيرت هذه الدفعة أو لم يعد تعديلها متاحًا. حدّث القائمة.",
	"Too many batches are paused or canceled. Resume a batch and try again.":
		"عدد الدفعات الموقوفة أو الملغاة كبير جدًا. استأنف إحدى الدفعات وحاول مرة أخرى.",
	"The batch change could not be confirmed. Refresh the list before retrying.":
		"تعذر تأكيد تغيير الدفعة. حدّث القائمة قبل إعادة المحاولة.",
	"Cancel this scheduled email?": "هل تريد إلغاء هذه الرسالة المجدولة؟",
	"Cancel scheduled email: {subject}": "إلغاء الرسالة المجدولة: {subject}",
	"Cancel email": "إلغاء الرسالة",
	Keep: "إبقاء",
	"Email templates": "قوالب البريد الإلكتروني",
	"Saved templates and layouts": "القوالب والتصاميم المحفوظة",
	"Select a template or layout to inspect and preview it.": "اختر قالبًا أو تصميمًا لاستعراضه ومعاينته.",
	"Message template": "قالب رسالة",
	Layout: "تصميم",
	"New layout": "تصميم جديد",
	"Edit layout": "تعديل التصميم",
	"Template type": "نوع القالب",
	"The type cannot be changed after creation.": "لا يمكن تغيير النوع بعد الإنشاء.",
	"Layout name": "اسم التصميم",
	"Layout reference (required)": "مرجع التصميم (مطلوب)",
	"Layout references start with an English letter and can include digits, dots, hyphens and underscores.":
		"يبدأ مرجع التصميم بحرف إنجليزي ويمكن أن يتضمن أرقامًا ونقاطًا وشرطات وشرطات سفلية.",
	"No layout": "بدون تصميم",
	"Layout unavailable in the loaded list": "التصميم غير متاح في القائمة المحمّلة",
	"A layout wraps matching text or HTML bodies; other bodies remain unchanged.":
		"يحيط التصميم بالمحتوى النصي أو HTML المطابق، وتبقى المحتويات الأخرى دون تغيير.",
	"The selected layout is unavailable in the loaded list. Reload templates or choose an available layout before saving.":
		"التصميم المحدد غير متاح في القائمة المحمّلة. أعد تحميل القوالب أو اختر تصميمًا متاحًا قبل الحفظ.",
	"Include this placeholder exactly once in each body you provide:":
		"أدرج هذا العنصر النائب مرة واحدة فقط في كل محتوى تضيفه:",
	"The message body replaces it when a template uses this layout.":
		"يحل محتوى الرسالة محله عند استخدام القالب لهذا التصميم.",
	"Save layout": "حفظ التصميم",
	"Delete layout": "حذف التصميم",
	"Delete this layout?": "هل تريد حذف هذا التصميم؟",
	"Layout deleted.": "تم حذف التصميم.",
	"Layout saved. Select it in a message template to reuse its content.":
		"تم حفظ التصميم. اختره في قالب رسالة لإعادة استخدام محتواه.",
	"Unable to save the layout. Check its reference and content placeholders.":
		"تعذر حفظ التصميم. تحقّق من مرجعه والعناصر النائبة للمحتوى.",
	"The selected layout is unavailable. Reload templates and select an available layout.":
		"التصميم المحدد غير متاح. أعد تحميل القوالب واختر تصميمًا متاحًا.",
	"This layout is used by a template. Remove the association before deleting it.":
		"يستخدم أحد القوالب هذا التصميم. أزل الارتباط قبل حذفه.",
	"The preview shows a sample placeholder where the message body will appear.":
		"تُظهر المعاينة عنصرًا نائبًا في الموضع الذي سيظهر فيه محتوى الرسالة.",
	"Unable to render. Check the template, selected layout, and test data.":
		"تعذرت المعاينة. تحقّق من القالب والتصميم المحدد وبيانات الاختبار.",
	"Version history": "سجل الإصدارات",
	Version: "الإصدار",
	"Latest saved": "آخر إصدار محفوظ",
	"Load version": "تحميل الإصدار",
	"View version": "عرض الإصدار",
	"Load version {version}": "تحميل الإصدار {version}",
	"View version {version}": "عرض الإصدار {version}",
	"Loaded version": "الإصدار المحمّل",
	"The 20 most recent saved versions are kept. Earlier versions of existing templates may not be available.":
		"يتم الاحتفاظ بآخر 20 إصدارًا محفوظًا. قد لا تتوفر الإصدارات الأقدم للقوالب الموجودة مسبقًا.",
	"Unable to load version history. Try again.": "تعذر تحميل سجل الإصدارات. حاول مرة أخرى.",
	"Unable to load this version. It may no longer be available.": "تعذر تحميل هذا الإصدار. ربما لم يعد متاحًا.",
	"Version loaded. Save the template to apply it as a new version.":
		"تم تحميل الإصدار. احفظ القالب لتطبيقه كإصدار جديد.",
	"Version loaded for preview.": "تم تحميل الإصدار للمعاينة.",
	"This version matches the saved template.": "يتطابق هذا الإصدار مع القالب المحفوظ.",
	"Create reusable messages and test them in this environment.":
		"أنشئ رسائل قابلة لإعادة الاستخدام واختبرها في هذه البيئة.",
	"New template": "قالب جديد",
	"Duplicate as draft": "نسخ كمسودة",
	"Copy from another environment": "نسخ من بيئة أخرى",
	"Choose a template or layout you can read. The copy will be an unsaved draft in this environment.":
		"اختر قالبًا أو تصميمًا يمكنك قراءته. ستكون النسخة مسودة غير محفوظة في هذه البيئة.",
	"Unable to load source choices. Try again.": "تعذر تحميل خيارات المصدر. حاول مرة أخرى.",
	"Source group": "مجموعة المصدر",
	"Source project": "مشروع المصدر",
	"Source environment": "بيئة المصدر",
	"Source template or layout": "قالب أو تصميم المصدر",
	"Select a template or layout": "اختر قالبًا أو تصميمًا",
	"No other environments are available in this project.": "لا توجد بيئات أخرى متاحة في هذا المشروع.",
	"No templates are available in the source environment.": "لا توجد قوالب متاحة في بيئة المصدر.",
	"Copy into draft": "نسخ إلى مسودة",
	"Draft copied from another environment. Review it before saving.": "تم نسخ المسودة من بيئة أخرى. راجعها قبل الحفظ.",
	"Draft copied. Choose a destination layout or no layout before saving.":
		"تم نسخ المسودة. اختر تصميمًا في الوجهة أو اختر عدم استخدام تصميم قبل الحفظ.",
	"Unable to copy the source. It may have changed or your access may have ended.":
		"تعذر نسخ المصدر. قد يكون تغيّر أو انتهت صلاحية وصولك إليه.",
	"Choose a destination layout": "اختر تصميمًا في الوجهة",
	"The source uses a layout. Choose a layout in this environment or select no layout.":
		"يستخدم المصدر تصميمًا. اختر تصميمًا في هذه البيئة أو اختر عدم استخدام تصميم.",
	"Draft copied. Enter a new name before saving.": "تم نسخ المسودة. أدخل اسمًا جديدًا قبل الحفظ.",
	"Draft copied. Enter a new name; the selected layout uses its current version.":
		"تم نسخ المسودة. أدخل اسمًا جديدًا؛ يستخدم التصميم المحدد إصداره الحالي.",
	"Unable to load email templates. Try again.": "تعذر تحميل قوالب البريد الإلكتروني. حاول مرة أخرى.",
	"Discard unsaved template changes?": "هل تريد تجاهل تغييرات القالب غير المحفوظة؟",
	"Template saved. Use its ID or application reference in your test application.":
		"تم حفظ القالب. استخدم معرّفه أو مرجع التطبيق في تطبيق الاختبار.",
	"This template changed elsewhere. Reload it before saving.": "تغيّر هذا القالب في مكان آخر. أعد تحميله قبل الحفظ.",
	"Unable to save the template. Check the fields and try again.": "تعذر حفظ القالب. تحقق من الحقول وحاول مرة أخرى.",
	"The save could not be confirmed. Reload templates before retrying.":
		"تعذر تأكيد الحفظ. أعد تحميل القوالب قبل إعادة المحاولة.",
	"Saved template reloaded.": "تمت إعادة تحميل القالب المحفوظ.",
	"Unable to reload this template. It may have been deleted.": "تعذرت إعادة تحميل القالب. ربما تم حذفه.",
	"Delete this email template?": "هل تريد حذف قالب البريد الإلكتروني؟",
	"Template deleted.": "تم حذف القالب.",
	"The deletion could not be confirmed. Reload templates before retrying.":
		"تعذر تأكيد الحذف. أعد تحميل القوالب قبل إعادة المحاولة.",
	"Test data must be a JSON object.": "يجب أن تكون بيانات الاختبار كائن JSON.",
	"Unable to render this template. Check its syntax and test data.":
		"تعذر عرض القالب. تحقق من صياغته وبيانات الاختبار.",
	"Reload saved version": "إعادة تحميل النسخة المحفوظة",
	"Reload templates": "إعادة تحميل القوالب",
	"Loading templates…": "جارٍ تحميل القوالب…",
	"Saved templates": "القوالب المحفوظة",
	"Find a template": "البحث عن قالب",
	"No templates match your search.": "لا توجد قوالب تطابق البحث.",
	"No templates yet. Create one to test a reusable message.":
		"لا توجد قوالب بعد. أنشئ قالبًا لاختبار رسالة قابلة لإعادة الاستخدام.",
	"No templates are available in this environment.": "لا توجد قوالب متاحة في هذه البيئة.",
	"Select a template to inspect and preview it.": "اختر قالبًا لاستعراضه ومعاينته.",
	"Edit template": "تعديل القالب",
	"Template ID": "معرّف القالب",
	"Use variables such as": "استخدم متغيرات مثل",
	"Test data is used only for this preview.": "تُستخدم بيانات الاختبار لهذه المعاينة فقط.",
	"For a list, repeat content with:": "لتكرار المحتوى لكل عنصر في قائمة، استخدم:",
	"For a nested object, use:": "لاستخدام كائن متداخل، استخدم:",
	"Template name": "اسم القالب",
	"Application reference (optional)": "مرجع التطبيق (اختياري)",
	Reference: "المرجع",
	"Use your application's template key or positive numeric ID. Keys start with an English letter and can include digits, dots, hyphens and underscores. IDs cannot start with zero.":
		"استخدم مفتاح القالب أو معرّفه الرقمي الموجب في تطبيقك. تبدأ المفاتيح بحرف إنجليزي ويمكن أن تتضمن أرقامًا ونقاطًا وشرطات وشرطات سفلية. لا تبدأ المعرّفات بصفر.",
	"This reference is already used in this environment. Choose another.":
		"هذا المرجع مستخدم بالفعل في هذه البيئة. اختر مرجعًا آخر.",
	"Email subject": "موضوع البريد",
	"Plain text body": "محتوى النص العادي",
	"HTML body": "محتوى HTML",
	"Provide at least a plain text or HTML body.": "أدخل محتوى نصيًا عاديًا أو محتوى HTML على الأقل.",
	"Save template": "حفظ القالب",
	"Delete template": "حذف القالب",
	"Test a preview": "اختبار المعاينة",
	"Test data (JSON)": "بيانات الاختبار (JSON)",
	"Working…": "جارٍ التنفيذ…",
	"Render preview": "عرض المعاينة",
	"Preview format": "صيغة المعاينة",
	"HTML preview": "معاينة HTML",
	"Ministry of Industry and Mineral Resources": "وزارة الصناعة والثروة المعدنية",
	"Developer workspace": "مساحة عمل المطورين",
	"Skip to content": "تجاوز إلى المحتوى",
	"Open mailbox menu": "فتح قائمة صندوق الوارد",
	"Open navigation": "فتح التنقل",
	"Close navigation": "إغلاق التنقل",
	"Main navigation": "التنقل الرئيسي",
	Workspace: "مساحة العمل",
	Capture: "البيانات المستقبلة",
	Projects: "المشاريع",
	Project: "المشروع",
	Inbox: "صندوق الوارد",
	"Project context": "سياق المشروع",
	"Workspace context": "سياق مساحة العمل",
	"Select group": "اختر مجموعة",
	"Search groups": "ابحث في المجموعات",
	"Search projects": "ابحث في المشاريع",
	"Search environments": "ابحث في البيئات",
	"No matches": "لا توجد نتائج",
	"Switched context": "تم تبديل السياق",
	"Group context": "سياق المجموعة",
	"Environment context": "سياق البيئة",
	Apply: "تطبيق",
	"Browse all projects": "تصفح كل المشاريع",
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
	"Open in MIM API Studio": "فتح في MIM API Studio",
	"Open MIM API Studio (embedded)": "فتح MIM API Studio (مدمج)",
	"Separate product — embedded via DevLab integration": "منتج منفصل — مدمج عبر تكامل DevLab",
	"Separate product — postMessage token handoff (no iframe cookie SSO)":
		"منتج منفصل — تسليم رمز عبر postMessage (بدون SSO عبر كوكيز الإطار)",
	"Open in new tab": "فتح في تبويب جديد",
	"Unable to open MIM API Studio.": "تعذر فتح MIM API Studio.",
	"Manage projects, access and your account.": "أدر المشاريع والصلاحيات وحسابك.",
	"Projects, access and your account in one place.": "المشاريع والصلاحيات وحسابك في مكان واحد.",
	"Account, access, environment credentials, cleanup, and appearance in one place.":
		"الحساب والصلاحيات وبيانات اعتماد البيئة والتنظيف والمظهر في مكان واحد.",
	"Account, access, credentials, cleanup, appearance, connection guidance, and local API docs.":
		"الحساب والصلاحيات وبيانات الاعتماد والتنظيف والمظهر وإرشاد الربط وتوثيق واجهة البرمجة المحلي.",
	"Account, access, credentials, cleanup, appearance, connection guidance, local API docs, and advanced tools.":
		"الحساب والصلاحيات وبيانات الاعتماد والتنظيف والمظهر وإرشاد الربط وتوثيق واجهة البرمجة المحلي والأدوات المتقدمة.",
	"Organize access, environments, appearance, connection guidance, API docs, developer tools, and instance captures.":
		"نظّم الصلاحيات والبيئات والمظهر وإرشاد الربط وتوثيق واجهة البرمجة وأدوات المطورين والبيانات المستقبلة على مستوى النظام.",
	"Jump to": "انتقال إلى",
	"Access and organization": "الوصول والتنظيم",
	"Projects, groups, and local accounts for this workspace.":
		"المشاريع والمجموعات والحسابات المحلية لمساحة العمل هذه.",
	"Credentials and retention for the selected project environment.":
		"بيانات الاعتماد والاحتفاظ لبيئة المشروع المحددة.",
	"Projects and environments": "المشاريع والبيئات",
	"Create projects and manage environments, access and credentials.":
		"أنشئ المشاريع وأدر البيئات والصلاحيات وبيانات الاتصال.",
	"Groups and members": "المجموعات والأعضاء",
	"Organize projects and manage group membership.": "نظّم المشاريع وأدر عضوية المجموعات.",
	"View project access, environments and connections.": "اعرض صلاحيات المشروع وبيئاته واتصالاته.",
	"Connect applications and CI to a project environment.": "اربط التطبيقات وأنظمة التكامل المستمر ببيئة المشروع.",
	"View your groups and their members.": "اعرض مجموعاتك وأعضاءها.",
	Account: "الحساب",
	"Local users and passwords for this DevLab workspace.": "المستخدمون المحليون وكلمات المرور لمساحة عمل DevLab هذه.",
	"Signed in as": "مسجّل الدخول باسم",
	"Open account settings to change your local password.": "افتح إعدادات الحساب لتغيير كلمة المرور المحلية.",
	"Users and grants": "المستخدمون والصلاحيات",
	"Organize projects and who can access each environment.": "نظّم المشاريع ومن يمكنه الوصول إلى كل بيئة.",
	"Environment credentials": "بيانات اعتماد البيئة",
	"Issue and revoke service credentials for a selected environment.": "أصدر وألغِ بيانات اعتماد الخدمة لبيئة محددة.",
	"Open workspaces accept captures without issued service credentials.":
		"تقبل مساحات العمل المفتوحة البيانات المستقبلة دون إصدار بيانات اعتماد خدمة.",
	"Open the environment settings panel for this workspace.": "افتح لوحة إعدادات البيئة لمساحة العمل هذه.",
	"Manage service credentials for a project environment.": "أدر بيانات اعتماد الخدمة لبيئة المشروع.",
	"Retention and cleanup": "الاحتفاظ والتنظيف",
	"Automatic cleanup keeps environment captures for a chosen retention window.":
		"يبقي التنظيف التلقائي سجلات البيئة لمدة الاحتفاظ المحددة.",
	"Set retention hours for captured records in an environment.": "عيّن ساعات الاحتفاظ بالسجلات المستقبلة في بيئة.",
	"Appearance and language": "المظهر واللغة",
	"Theme and language also remain available from the workspace header.":
		"يبقى المظهر واللغة متاحين أيضًا من ترويسة مساحة العمل.",
	Language: "اللغة",
	"Connection and documentation": "الربط والتوثيق",
	"Local connection guidance and API documentation for this DevLab workspace.":
		"إرشاد الربط المحلي وتوثيق واجهة البرمجة لمساحة عمل DevLab هذه.",
	"Connection guide": "دليل الربط",
	"Open the locally served API docs for this instance.": "افتح توثيق واجهة البرمجة المحلي لهذه النسخة.",
	"More settings": "المزيد من الإعدادات",
	"Connection entry points and secondary workspace tools.": "نقاط دخول الربط وأدوات مساحة العمل الثانوية.",
	"Secondary workspace tools. Advanced panels remain under this section.":
		"أدوات مساحة العمل الثانوية. تبقى اللوحات المتقدمة ضمن هذا القسم.",
	"Advanced tools": "الأدوات المتقدمة",
	"HTTP mocks, AI provider admin, audit, and email analysis entry points. Expand only when you need them.":
		"نقاط دخول محاكاة HTTP وإدارة مزودي الذكاء الاصطناعي والتدقيق وتحليل البريد. وسّعها فقط عند الحاجة.",
	"Show advanced tools": "إظهار الأدوات المتقدمة",
	"Some advanced tool panels remain English-oriented until they are localized.":
		"تبقى بعض لوحات الأدوات المتقدمة بالإنجليزية حتى تتم ترجمتها.",
	"Advanced tool chrome is localized. Editors, audit payloads, and analysis findings may remain English.":
		"واجهة الأدوات المتقدمة مترجمة. قد تبقى المحررات وحمولات التدقيق ونتائج التحليل بالإنجليزية.",
	"Advanced tool bodies are localized. Audit action or status codes and analysis finding text may remain English.":
		"أجسام الأدوات المتقدمة مترجمة. قد تبقى رموز إجراءات أو حالات التدقيق ونصوص نتائج التحليل بالإنجليزية.",
	"Advanced tool bodies are localized. Spam or HTML-check finding text from analysis services may remain English.":
		"أجسام الأدوات المتقدمة مترجمة. قد تبقى نصوص نتائج فحص الرسائل المزعجة أو HTML من خدمات التحليل بالإنجليزية.",
	"Residual English: audit action or status codes, and spam or HTML-check finding text from analysis services.":
		"متبقٍ بالإنجليزية: رموز إجراءات أو حالات التدقيق، ونصوص نتائج فحص الرسائل المزعجة أو HTML من خدمات التحليل.",
	"Residual English: analysis-service spam rule catalog Name/Description, and caniemail HTML-check dataset finding text.":
		"متبقٍ بالإنجليزية: اسم/وصف كتالوج قواعد الرسائل المزعجة من خدمة التحليل، ونصوص نتائج مجموعة بيانات caniemail لفحص HTML.",
	"Signed in": "تم تسجيل الدخول",
	"Signed out": "تم تسجيل الخروج",
	"Created a group": "تم إنشاء مجموعة",
	"Deleted a group": "تم حذف مجموعة",
	"Added a group member": "تمت إضافة عضو إلى المجموعة",
	"Removed a group member": "تمت إزالة عضو من المجموعة",
	"Created a project": "تم إنشاء مشروع",
	"Created a local user": "تم إنشاء مستخدم محلي",
	"Disabled a local user": "تم تعطيل مستخدم محلي",
	"Reset a local user password": "تمت إعادة تعيين كلمة مرور مستخدم محلي",
	"Changed local password": "تم تغيير كلمة المرور المحلية",
	"Added a project member": "تمت إضافة عضو إلى المشروع",
	"Removed a project member": "تمت إزالة عضو من المشروع",
	"Created an environment": "تم إنشاء بيئة",
	"Issued a service credential": "تم إصدار بيانات اعتماد للخدمة",
	"Revoked a service credential": "تم إلغاء بيانات اعتماد للخدمة",
	"Updated AI provider settings": "تم تحديث إعدادات مزود الذكاء الاصطناعي",
	"Succeeded (200)": "نجح (200)",
	"Created (201)": "تم الإنشاء (201)",
	"No content (204)": "لا محتوى (204)",
	"Bad request (400)": "طلب غير صالح (400)",
	"Unauthorized (401)": "غير مصرح (401)",
	"Forbidden (403)": "محظور (403)",
	"Not found (404)": "غير موجود (404)",
	"Conflict (409)": "تعارض (409)",
	"Unprocessable (422)": "غير قابل للمعالجة (422)",
	"Too many requests (429)": "طلبات كثيرة جدًا (429)",
	"Server error (500)": "خطأ في الخادم (500)",
	"Unavailable (503)": "غير متاح (503)",
	"HTML check failed to load:": "تعذر تحميل فحص HTML:",
	support: "الدعم",
	"{percent}% supported": "{percent}% مدعوم",
	"{percent}% partially supported": "{percent}% مدعوم جزئيًا",
	"{percent}% not supported": "{percent}% غير مدعوم",
	"calculated from {count} tests": "محسوب من {count} اختبارات",
	"Tested platforms:": "المنصات المختبرة:",
	"{count} Warnings from {nodes} HTML nodes:": "{count} تحذيرات من {nodes} عقد HTML:",
	"<script> element": "عنصر <script>",
	"JavaScript is not supported in any email client.": "JavaScript غير مدعوم في أي عميل بريد.",
	"DevLab rule row": "صف قاعدة DevLab",
	"DevLab verifies this spam rule row is localized.": "يتحقق DevLab من أن صف قاعدة الرسائل المزعجة هذا مترجم.",
	CSS: "CSS",
	"Test category": "فئة الاختبار",
	"The number of times this was detected": "عدد مرات اكتشاف ذلك",
	"Partial support": "دعم جزئي",
	"Detected {count} {title} property in the CSS styles, but unable to test if used or not.":
		"اكتُشفت خاصية {title} مرة واحدة ({count}) في أنماط CSS، وتعذر اختبار استخدامها.",
	"Detected {count} {title} properties in the CSS styles, but unable to test if used or not.":
		"اكتُشفت {count} خصائص {title} في أنماط CSS، وتعذر اختبار استخدامها.",
	"Clients with partial or no support:": "العملاء ذوو الدعم الجزئي أو بلا دعم:",
	"See notes": "انظر الملاحظات",
	"Online reference": "مرجع عبر الإنترنت",
	"Scores based on {tests} tests of HTML and CSS properties using compatibility data from caniemail.com.":
		"الدرجات مبنية على {tests} اختبارًا لخصائص HTML وCSS باستخدام بيانات التوافق من caniemail.com.",
	"About HTML check": "عن فحص HTML",
	"What is HTML check?": "ما فحص HTML؟",
	"The support for HTML/CSS messages varies greatly across email clients. HTML check attempts to calculate the overall support for your email for all selected platforms to give you some idea of the general compatibility of your HTML email.":
		"يتفاوت دعم رسائل HTML/CSS كثيرًا بين عملاء البريد. يحاول فحص HTML حساب الدعم الإجمالي لرسالتك عبر المنصات المحددة لإعطاء فكرة عن توافق بريد HTML.",
	"How does it work?": "كيف يعمل؟",
	"Internally the original HTML message is run against {tests} different HTML and CSS tests. All tests (except for script tags) correspond to a test on caniemail.com, and the final score is calculated using the available compatibility data.":
		"داخليًا تُشغَّل رسالة HTML الأصلية مقابل {tests} اختبارًا مختلفًا لـ HTML وCSS. كل الاختبارات (باستثناء وسوم script) تقابل اختبارًا على caniemail.com، وتُحسب الدرجة النهائية من بيانات التوافق المتاحة.",
	"CSS support is difficult to test programmatically, especially when a message contains style blocks or remote stylesheets. Unless remote CSS and fonts are blocked, remote stylesheets are downloaded and injected as style blocks, then inlined onto matching HTML elements. This gives MIM DevLab fairly accurate results.":
		"دعم CSS يصعب اختباره برمجيًا، خاصة عندما تحتوي الرسالة على كتل أنماط أو أوراق أنماط بعيدة. ما لم يُحظر CSS والخطوط البعيدة، تُنزَّل أوراق الأنماط البعيدة وتُحقن ككتل أنماط ثم تُضمَّن داخل عناصر HTML المطابقة. يمنح ذلك MIM DevLab نتائج دقيقة إلى حد معقول.",
	"CSS properties such as @font-face, :visited, and :hover cannot be inlined, so they are searched for within CSS blocks. That method is not accurate because MIM DevLab does not know how many nodes they apply to, if any, so they are weighted lightly (5%) so they do not dominate the score. An email that links the full Bootstrap CSS is an example, because it contains many unused attributes.":
		"خصائص CSS مثل @font-face و:visited و:hover لا يمكن تضمينها، لذا يُبحث عنها داخل كتل CSS. هذه الطريقة غير دقيقة لأن MIM DevLab لا يعرف عدد العقد التي تنطبق عليها إن وُجدت، لذلك تُوزن بخفة (5%) حتى لا تهيمن على الدرجة. مثال ذلك بريد يربط كامل CSS لـ Bootstrap لأنه يحتوي سمات كثيرة غير مستخدمة.",
	"All warnings are displayed with their support and any specific notes. You decide what to do with that information and how much it may affect your message.":
		"تُعرض كل التحذيرات مع دعمها وأي ملاحظات محددة. أنت تقرر ماذا تفعل بهذه المعلومات ومدى تأثيرها على رسالتك.",
	"Is the final score accurate?": "هل الدرجة النهائية دقيقة؟",
	'There are many ways to define "accurate" and how to calculate an email compatibility score. There is also no way to programmatically determine how relevant a single test is to the entire email.':
		'هناك طرق كثيرة لتعريف "الدقة" ولحساب درجة توافق البريد. ولا توجد طريقة برمجية لتحديد مدى صلة اختبار واحد بالرسالة كاملة.',
	"For each test, MIM DevLab calculates unsupported and partially supported percentages from the number of matches against the total number of HTML nodes. The maximum unsupported and partially supported weighted scores are then used for the final score (worst case).":
		"لكل اختبار يحسب MIM DevLab نسب غير المدعوم والمدعوم جزئيًا من عدد المطابقات مقابل إجمالي عقد HTML. ثم تُستخدم أعلى الدرجات الموزونة لغير المدعوم والمدعوم جزئيًا للدرجة النهائية (أسوأ حالة).",
	"In simple terms: assume a script node has 100% failure (not supported in any email client) and a paragraph node has 100% pass (supported).":
		"ببساطة: افترض أن عقدة script تفشل بنسبة 100% (غير مدعومة في أي عميل بريد) وأن عقدة فقرة تنجح بنسبة 100% (مدعومة).",
	"An email with only a single script node: the final score is 0% supported.":
		"بريد يحتوي عقدة script واحدة فقط: الدرجة النهائية 0% مدعوم.",
	"An email with one script node and one paragraph node: the final score is 50% supported.":
		"بريد يحتوي عقدة script واحدة وعقدة فقرة واحدة: الدرجة النهائية 50% مدعوم.",
	"An email with one script node and two paragraph nodes: the final score is 66.67% supported.":
		"بريد يحتوي عقدة script واحدة وعقدتي فقرة: الدرجة النهائية 66.67% مدعوم.",
	"MIM DevLab sorts warnings by their weighted unsupported scores.":
		"يرتب MIM DevLab التحذيرات حسب درجاتها الموزونة لغير المدعوم.",
	"What about invalid HTML?": "ماذا عن HTML غير الصالح؟",
	"HTML check does not detect if the original HTML is valid. In order to detect applied styles to every node, the HTML email is run through a parser which is very good at turning invalid input into valid output. It is what it is...":
		"لا يكتشف فحص HTML ما إذا كان HTML الأصلي صالحًا. لاكتشاف الأنماط المطبّقة على كل عقدة، يُمرَّر البريد عبر محلل يحوّل الإدخال غير الصالح إلى إخراج صالح.",
	"HTTP mocks": "محاكاة HTTP",
	"Configure API mock responses for the selected environment inbox.":
		"اضبط استجابات محاكاة واجهة البرمجة لصندوق وارد البيئة المحددة.",
	"Email analysis": "تحليل البريد",
	"Open instance email, then run analysis with an explicit action on a selected message.":
		"افتح بريد النسخة، ثم شغّل التحليل بإجراء صريح على رسالة محددة.",
	"Recent audit events": "أحداث التدقيق الأخيرة",
	"Recent sign-ins, sign-outs, and management actions across this instance.":
		"عمليات تسجيل الدخول والخروج وإجراءات الإدارة الأخيرة عبر هذه النسخة.",
	"Refresh audit log": "تحديث سجل التدقيق",
	"Unable to load the audit log.": "تعذر تحميل سجل التدقيق.",
	"No events found.": "لم يتم العثور على أحداث.",
	Time: "الوقت",
	Actor: "الفاعل",
	Action: "الإجراء",
	Accounts: "الحسابات",
	"Manage local users and passwords.": "أدر المستخدمين المحليين وكلمات المرور.",
	"Change your password.": "غيّر كلمة المرور الخاصة بك.",
	"Instance-wide captures": "البيانات المستقبلة على مستوى النظام",
	"Instance-wide": "على مستوى النظام",
	"Instance-wide email": "البريد على مستوى النظام",
	"Instance-wide SMS": "الرسائل النصية على مستوى النظام",
	"Instance-wide webhooks": "إشعارات الويب على مستوى النظام",
	"Capture channels": "قنوات الالتقاط",
	"Email, SMS and Webhooks": "البريد والرسائل النصية وإشعارات الويب",
	"Open the same Email, SMS, and Webhooks pages as the sidebar. Search, select, and inspect captures for the current project environment.":
		"افتح صفحات البريد والرسائل النصية وإشعارات الويب نفسها من الشريط الجانبي. ابحث وحدد وافحص البيانات المستقبلة لبيئة المشروع الحالية.",
	"Open Email": "فتح البريد",
	"Open SMS": "فتح الرسائل النصية",
	"Open Webhooks": "فتح إشعارات الويب",
	"Secondary route": "مسار ثانوي",
	"Secondary routes": "مسارات ثانوية",
	"This capture list is instance-wide and secondary. Project Email, SMS, and Webhooks remain the primary capture surfaces.":
		"قائمة الاستقبال هذه على مستوى المثيل وثانوية. بريد المشروع والرسائل النصية وخطافات الويب تبقى الأسطح الأساسية.",
	"This capture list is instance-wide and secondary. Project Inbox remains the primary capture surface.":
		"قائمة الالتقاط هذه على مستوى النظام وثانوية. يبقى صندوق وارد المشروع سطح الالتقاط الأساسي.",
	"Secondary routes for instance-wide email, SMS, and webhooks. Project Email, SMS, and Webhooks remain the primary capture surfaces.":
		"مسارات ثانوية للبريد والرسائل النصية وإشعارات الويب على مستوى النظام. بريد المشروع والرسائل النصية وخطافات الويب تبقى الأسطح الأساسية.",
	"Secondary routes for instance-wide email, SMS, and webhooks. Project Inbox remains the primary capture surface.":
		"مسارات ثانوية للبريد والرسائل النصية وإشعارات الويب على مستوى النظام. يبقى صندوق وارد المشروع سطح الالتقاط الأساسي.",
	"Back to Settings": "العودة إلى الإعدادات",
	"Open Project Inbox": "فتح صندوق وارد المشروع",
	"View the instance-wide mailboxes available to administrators.":
		"اعرض صناديق الوارد المتاحة للمديرين على مستوى النظام.",
	"View captures across this open workspace.": "اعرض البيانات المستقبلة في مساحة العمل المفتوحة هذه.",
	"Unable to load settings. Refresh and try again.": "تعذر تحميل الإعدادات. حدّث الصفحة وحاول مرة أخرى.",
	"Unable to load account settings. Refresh and try again.": "تعذر تحميل إعدادات الحساب. حدّث الصفحة وحاول مرة أخرى.",
	"Local accounts are not enabled in this workspace.": "الحسابات المحلية غير مفعّلة في مساحة العمل هذه.",
	"Manage project access, environments and connections.": "أدر صلاحيات المشروع وبيئاته واتصالاته.",
	"Inspect captured activity in your selected environment.": "استعرض البيانات المستقبلة في البيئة المحددة.",
	"This workspace accepts captures and API requests without credentials.":
		"تستقبل مساحة العمل هذه البيانات وطلبات واجهة البرمجة دون بيانات اعتماد.",
	"Email and SMS are captured for testing; they are not delivered.":
		"تُلتقط رسائل البريد والرسائل النصية للاختبار ولا تُرسل إلى المستلمين.",
	"The complete email, including attachments, will be sent to the configured analysis service, which may be external.":
		"ستُرسل رسالة البريد كاملة، بما فيها المرفقات، إلى خدمة التحليل المُعدّة، وقد تكون خارجية.",
	"Ask your administrator where analysis runs before continuing.": "اسأل المسؤول عن مكان إجراء التحليل قبل المتابعة.",
	"Analysis destination": "وجهة التحليل",
	"Spam Analysis": "تحليل الرسائل المزعجة",
	Help: "مساعدة",
	Spam: "مزعج",
	"Not spam": "غير مزعج",
	Score: "الدرجة",
	Rule: "القاعدة",
	"Rule name": "اسم القاعدة",
	Description: "الوصف",
	"About Spam Analysis": "عن تحليل الرسائل المزعجة",
	"What is Spam Analysis?": "ما تحليل الرسائل المزعجة؟",
	"How does the point system work?": "كيف يعمل نظام النقاط؟",
	"The default threshold is 5. Scores below 5 are not spam; scores of 5 or more are spam.":
		"الحد الافتراضي هو 5. الدرجات الأقل من 5 غير مزعجة، والدرجات 5 فأكثر مزعجة.",
	"What if I disagree with the results?": "ماذا لو اختلفت مع النتائج؟",
	"Where can I learn about the matched rules?": "أين أجد معلومات عن القواعد المطابقة؟",
	"The connection to this address is not encrypted by DevLab.": "لا يشفّر DevLab الاتصال بهذا العنوان.",
	"Local socket; its path is hidden.": "مقبس محلي؛ مساره مخفي.",
	"The complete email, including attachments, will be sent over HTTPS to this endpoint.":
		"سيُرسل البريد الإلكتروني كاملًا، بما في ذلك المرفقات، عبر HTTPS إلى هذه الوجهة.",
	"The configured external endpoint is unavailable.": "الوجهة الخارجية المُعدّة غير متاحة.",
	"Destination unavailable.": "الوجهة غير متاحة.",
	"Analyze email": "تحليل البريد",
	"Analyze again": "إعادة التحليل",
	"Analyzing…": "جارٍ التحليل…",
	"Analysis could not be completed. Try again or ask your administrator to check the service.":
		"تعذر إكمال التحليل. أعد المحاولة أو اطلب من المسؤول التحقق من الخدمة.",
	"Use an environment-scoped developer credential to send captures. A viewer credential can read captures but cannot send them.":
		"استخدم بيانات اعتماد مطور مخصصة للبيئة لإرسال البيانات. يمكن لبيانات اعتماد المشاهد قراءة البيانات فقط.",
	"Manage service credentials": "إدارة بيانات اعتماد الخدمة",
	"Ask a project administrator to issue a service credential.": "اطلب من مدير المشروع إصدار بيانات اعتماد للخدمة.",
	"Connection details": "تفاصيل الاتصال",
	"API mocks": "محاكاة واجهات البرمجة",
	"API collections": "مجموعات واجهات البرمجة",
	"Save and share reusable API requests with this project.":
		"احفظ طلبات واجهات البرمجة وأعد استخدامها ومشاركتها ضمن هذا المشروع.",
	"Import JSON": "استيراد JSON",
	"New collection": "مجموعة جديدة",
	"Collection name": "اسم المجموعة",
	"Create a collection or import a MIM DevLab JSON collection to reuse requests across environments.":
		"أنشئ مجموعة أو استورد مجموعة JSON من MIM DevLab لإعادة استخدام الطلبات عبر البيئات.",
	"No API collections yet": "لا توجد مجموعات لواجهات البرمجة بعد",
	"Loading API collections…": "جارٍ تحميل مجموعات واجهات البرمجة…",
	"Project collections": "مجموعات المشروع",
	"Export JSON": "تصدير JSON",
	"Save name": "حفظ الاسم",
	Requests: "الطلبات",
	"Add request": "إضافة طلب",
	"Add an HTTP request to start this collection.": "أضف طلب HTTP لبدء هذه المجموعة.",
	"Edit request": "تعديل الطلب",
	"New request": "طلب جديد",
	"Request name": "اسم الطلب",
	"Request URL": "رابط الطلب",
	"Use the shared base URL placeholder shown here:": "استخدم عنصرًا نائبًا لعنوان البيئة الأساسي كما في المثال:",
	"Do not save authorization, cookies or API keys. Add authorization only when sending a request.":
		"لا تحفظ بيانات التفويض أو ملفات تعريف الارتباط أو مفاتيح API. أضف التفويض عند إرسال الطلب فقط.",
	"Save request": "حفظ الطلب",
	"GET and HEAD requests cannot include a body.": "لا يمكن أن تتضمن طلبات GET وHEAD محتوى.",
	"Run requests": "تشغيل الطلبات",
	"Requests run in this browser. External calls do not include DevLab session cookies, and redirects are blocked. The target must allow browser CORS access.":
		"تُشغّل الطلبات في هذا المتصفح. لا تتضمن الطلبات الخارجية ملفات جلسة DevLab، وتُمنع إعادة التوجيه. يجب أن تسمح الوجهة بطلبات CORS من المتصفح.",
	"Environment base URL": "عنوان البيئة الأساسي",
	"Credential header name": "اسم ترويسة بيانات الاعتماد",
	"Credential value for this run (optional)": "قيمة بيانات الاعتماد لهذا التشغيل (اختياري)",
	Response: "الاستجابة",
	"Response display is limited to 1 MiB.": "يقتصر عرض الاستجابة على ١ ميبيبايت.",
	"Set a valid HTTP or HTTPS base URL and check the request URL.":
		"أدخل عنوانًا أساسيًا صالحًا لـ HTTP أو HTTPS وتحقق من رابط الطلب.",
	"Check the request and credential header names and values.": "تحقق من أسماء ترويسات الطلب وبيانات الاعتماد وقيمها.",
	"The request timed out or was cancelled.": "انتهت مهلة الطلب أو تم إلغاؤه.",
	"The request failed or the target blocked browser access. Check its CORS policy and try again.":
		"فشل الطلب أو منعت الوجهة الوصول من المتصفح. تحقق من سياسة CORS وحاول مرة أخرى.",
	"Unable to load API collections. Try again.": "تعذر تحميل مجموعات واجهات البرمجة. حاول مرة أخرى.",
	"Unable to save the API collection. Try again.": "تعذر حفظ مجموعة واجهات البرمجة. حاول مرة أخرى.",
	"Unable to create the API collection.": "تعذر إنشاء مجموعة واجهات البرمجة.",
	"Unable to delete the API collection. Refresh and try again.":
		"تعذر حذف مجموعة واجهات البرمجة. حدّث الصفحة وحاول مرة أخرى.",
	"API collection created.": "تم إنشاء مجموعة واجهات البرمجة.",
	"API collection saved.": "تم حفظ مجموعة واجهات البرمجة.",
	"API collection deleted.": "تم حذف مجموعة واجهات البرمجة.",
	"Request removed from the collection.": "تمت إزالة الطلب من المجموعة.",
	"Choose an API collection file that is 1 MiB or smaller.": "اختر ملف مجموعة واجهات برمجة لا يتجاوز ١ ميبيبايت.",
	"API collection imported. Authorization headers were removed; enter a token only when you run a request.":
		"تم استيراد مجموعة واجهات البرمجة. أزيلت ترويسات التفويض؛ أدخل الرمز عند تشغيل الطلب فقط.",
	"Could not import this collection. Check its JSON structure and request fields.":
		"تعذر استيراد المجموعة. تحقق من بنية JSON وحقول الطلبات.",
	"A collection already has that name or the project reached its limit.":
		"يوجد اسم المجموعة مسبقًا أو بلغ المشروع الحد الأقصى للمجموعات.",
	"This project or collection is no longer available. Refresh the list.":
		"لم يعد هذا المشروع أو المجموعة متاحًا. حدّث القائمة.",
	"Check the request name, method, URL, headers and body. Credentials cannot be saved in a collection.":
		"تحقق من اسم الطلب وطريقته ورابطه وترويساته ومحتواه. لا يمكن حفظ بيانات الاعتماد ضمن المجموعة.",
	"Delete this API collection?": "هل تريد حذف مجموعة واجهات البرمجة؟",
	Send: "إرسال",
	"Sending…": "جارٍ الإرسال…",
	"Application metadata": "بيانات التطبيق الوصفية",
	"Requested engagement settings": "إعدادات التفاعل المطلوبة",
	"Requested delivery settings": "إعدادات التسليم المطلوبة",
	"Release is unavailable because the configured relay cannot guarantee this message's requested delivery settings.":
		"لا يمكن إعادة إرسال هذه الرسالة لأن وسيط الإرسال المُعدّ لا يضمن إعدادات التسليم المطلوبة لها.",
	"These are application requests only. They do not confirm delivery over TLS, certificate verification, or DKIM signing.":
		"هذه إعدادات طلبها التطبيق فقط. لا تؤكد تسليم الرسالة عبر TLS أو التحقق من الشهادة أو إجراء توقيع DKIM.",
	"The requested delivery settings could not be interpreted for this message.":
		"تعذّر تفسير إعدادات التسليم المطلوبة لهذه الرسالة.",
	"Require TLS": "اشتراط TLS",
	"Skip TLS certificate verification": "تخطي التحقق من شهادة TLS",
	"DKIM signing": "توقيع DKIM",
	"The application requested these settings. DevLab does not add tracking pixels or rewrite links.":
		"طلب التطبيق هذه الإعدادات. لا يضيف DevLab وحدات تتبع ولا يعيد كتابة الروابط.",
	"Some requested tracking settings could not be interpreted. Check the original email headers.":
		"تعذّر تفسير بعض إعدادات التتبع المطلوبة. راجع ترويسات الرسالة الأصلية.",
	"Open tracking": "تتبع الفتح",
	"Overall tracking": "التتبع العام",
	"Link tracking": "تتبع الروابط",
	"Click tracking": "تتبع النقرات",
	"Plain-text click tracking": "تتبع نقرات النص العادي",
	"HTML and text": "HTML والنص",
	None: "لا شيء",
	"HTML only": "HTML فقط",
	"Text only": "النص فقط",
	"Not specified": "غير محدد",
	Requested: "مطلوب",
	"Requested as MMS": "طُلب الإرسال كرسالة وسائط متعددة",
	"Not requested": "غير مطلوب",
	"Email tags": "وسوم البريد",
	Tags: "الوسوم",
	"No tags on this email.": "لا توجد وسوم لهذه الرسالة.",
	"Some application tags could not be added. Check the headers in the original email.":
		"تعذّرت إضافة بعض وسوم التطبيق. راجع الترويسات في الرسالة الأصلية.",
	"Add an optional tag header to group captured emails:": "أضف ترويسة وسم اختيارية لتجميع رسائل البريد المستقبلة:",
	"New email tag": "وسم جديد للرسالة",
	"Add tag": "إضافة وسم",
	"Remove tag {tag}": "إزالة الوسم {tag}",
	"Show emails with tag {tag}": "عرض الرسائل ذات الوسم {tag}",
	"Filtered by tag:": "التصفية حسب الوسم:",
	"Clear filter": "مسح التصفية",
	"Enter a tag of up to 1,000 characters without control characters.":
		"أدخل وسمًا من ١٠٠٠ حرف كحد أقصى دون أحرف تحكم.",
	"This email has reached its tag limit. Remove a tag and try again.":
		"بلغت الرسالة الحد الأقصى للوسوم. أزل وسمًا وحاول مرة أخرى.",
	"Unable to update tags. Refresh and try again.": "تعذر تحديث الوسوم. حدّث الصفحة وحاول مرة أخرى.",
	"Some application metadata cannot be shown here. Check the headers in the original email.":
		"تعذّر عرض بعض بيانات التطبيق الوصفية هنا. راجع الترويسات في الرسالة الأصلية.",
	"Application metadata is shown with the capture and is not included in the raw email.":
		"تظهر بيانات التطبيق الوصفية مع الرسالة المستقبلة ولا تُدرج في البريد الخام.",
	"Example:": "مثال:",
	Method: "الطريقة",
	Status: "الحالة",
	Retry: "إعادة المحاولة",
	Delete: "حذف",
	Cancel: "إلغاء",
	"Loading…": "جارٍ التحميل…",
	"Return a response for a request while keeping its capture in this environment.":
		"أعد استجابة لطلب مع حفظ الطلب في هذه البيئة.",
	"Rules match the exact method and path; query parameters are ignored. Other requests receive the default response.":
		"تطابق القواعد طريقة الطلب ومساره بالكامل وتتجاهل معلمات الاستعلام. تتلقى الطلبات الأخرى الاستجابة الافتراضية.",
	"Create mock": "إنشاء محاكاة",
	"Reuse mocks": "إعادة استخدام المحاكاة",
	"Fixtures include response bodies and headers. Use synthetic data before sharing. Import adds all rules or none; existing matches are never replaced.":
		"تتضمن ملفات المحاكاة محتوى الاستجابات وترويساتها. استخدم بيانات تجريبية قبل المشاركة. يضيف الاستيراد جميع القواعد أو لا يضيف أيًا منها، ولا يستبدل القواعد المطابقة.",
	"Export fixture": "تصدير ملف المحاكاة",
	"Fixture file": "ملف المحاكاة",
	"Import fixture": "استيراد ملف المحاكاة",
	"Processing…": "جارٍ المعالجة…",
	"Unable to export the fixture. Check your access and try again.":
		"تعذر تصدير ملف المحاكاة. تحقق من صلاحية وصولك وحاول مرة أخرى.",
	"The fixture must be 12 MiB or less.": "يجب ألا يتجاوز ملف المحاكاة ١٢ ميبيبايت.",
	"Fixture imported. The mock list is up to date.": "تم استيراد ملف المحاكاة وتحديث القائمة.",
	"Fixture imported, but the list could not be refreshed. Retry to reload it.":
		"تم استيراد الملف، لكن تعذر تحديث القائمة. أعد المحاولة لتحميلها.",
	"Unable to read the fixture file. Choose another file and try again.":
		"تعذرت قراءة ملف المحاكاة. اختر ملفًا آخر وحاول مرة أخرى.",
	"Invalid fixture. Check the file and try again.": "ملف المحاكاة غير صالح. تحقق منه وحاول مرة أخرى.",
	"No mocks were imported. A method and path already exist, or the environment has reached its limit.":
		"لم تُستورد أي محاكاة. توجد قاعدة للطريقة والمسار نفسيهما، أو بلغت البيئة الحد الأقصى.",
	"Fixture processing is busy. Try again.": "معالجة ملفات المحاكاة مشغولة. حاول مرة أخرى.",
	"Could not confirm whether the fixture was imported. Refresh the list before trying again.":
		"تعذر تأكيد استيراد ملف المحاكاة. حدّث القائمة قبل إعادة المحاولة.",
	"New mock response": "استجابة محاكاة جديدة",
	"Edit mock response": "تعديل استجابة المحاكاة",
	"Edit mock {method} {path}": "تعديل محاكاة {method} {path}",
	"Save changes": "حفظ التغييرات",
	Edit: "تعديل",
	"Request path": "مسار الطلب",
	"Response status": "رمز الاستجابة",
	"Response body": "محتوى الاستجابة",
	"Response headers": "ترويسات الاستجابة",
	"Response delay (ms)": "تأخير الاستجابة (مللي ثانية)",
	"Response delay": "تأخير الاستجابة",
	"Wait before returning the response. Use 0 for an immediate response; maximum 10,000 ms.":
		"انتظر قبل إرجاع الاستجابة. استخدم 0 للاستجابة الفورية؛ الحد الأقصى ١٠٬٠٠٠ مللي ثانية.",
	"Header name {number}": "اسم الترويسة {number}",
	"Header value {number}": "قيمة الترويسة {number}",
	"Remove header {number}": "إزالة الترويسة {number}",
	"Add header": "إضافة ترويسة",
	"Up to 32 headers and 8,192 bytes in total. Ordinary values may use the same request placeholders as the body. Set-Cookie is allowed as a host-only cookie (no Domain), must not use placeholders or messagepit_session, and needs an isolated test hostname. Transport, CORS and DevLab headers remain reserved; set content type above.":
		"حتى ٣٢ ترويسة و٨٬١٩٢ بايت إجمالاً. يجوز للقيم العادية استخدام نفس عناصر الطلب النائبة كما في المحتوى. يُسمح بـ Set-Cookie كملف تعريف ارتباط للمضيف فقط (بدون Domain) ولا يجوز استخدام العناصر النائبة أو messagepit_session، ويحتاج اسم مضيف اختبار معزول. ترويسات النقل وCORS وDevLab تبقى محجوزة؛ حدّد نوع المحتوى أعلاه.",
	"Text up to 4,096 bytes. Leave empty for status 204, 205 or 304. Optional placeholders request.method, request.path, request.query, request.query.NAME and request.header.NAME (each inside double curly braces) echo the matched request; the expanded body must stay within 4,096 bytes.":
		"نص حتى ٤٬٠٩٦ بايت. اتركه فارغًا للرموز 204 و205 و304. العناصر النائبة الاختيارية request.method وrequest.path وrequest.query وrequest.query.NAME وrequest.header.NAME (كل منها داخل أقواس معقوفة مزدوجة) تعكس الطلب المطابق؛ ويجب ألا يتجاوز المحتوى بعد التوسيع ٤٬٠٩٦ بايت.",
	"Save mock": "حفظ المحاكاة",
	"No API mocks yet": "لا توجد محاكاة لواجهات البرمجة بعد",
	"Create a mock to test how your application handles a response without calling another service.":
		"أنشئ محاكاة لاختبار تعامل تطبيقك مع الاستجابة دون الاتصال بخدمة أخرى.",
	"Ask a project developer to manage mocks.": "اطلب من مطور المشروع إدارة المحاكاة.",
	"View response": "عرض الاستجابة",
	"Empty response body": "محتوى الاستجابة فارغ",
	"Delete mock {method} {path}": "حذف محاكاة {method} {path}",
	"A mock already uses this method and path, or this environment has reached its limit of 100 rules.":
		"توجد محاكاة لهذه الطريقة والمسار، أو بلغت البيئة الحد الأقصى وهو ١٠٠ قاعدة.",
	"This mock changed since it was opened, or another mock already uses this method and path. Change the match or cancel and reopen to refresh.":
		"تغيرت هذه المحاكاة منذ فتحها، أو توجد محاكاة أخرى للطريقة والمسار نفسيهما. غيّر المطابقة أو ألغِ التعديل وأعد فتحه لتحديث البيانات.",
	"Could not confirm whether the mock was updated. Cancel to reload its current response.":
		"تعذر تأكيد تحديث المحاكاة. ألغِ التعديل لإعادة تحميل الاستجابة الحالية.",
	"Check the method, path, response status, content type and headers, then try again.":
		"تحقق من الطريقة والمسار ورمز الاستجابة ونوع المحتوى والتأخير والترويسات ثم حاول مرة أخرى.",
	"Check the method, path, response status, content type, delay, headers and scenarios, then try again.":
		"تحقق من الطريقة والمسار ورمز الاستجابة ونوع المحتوى والتأخير والترويسات والسيناريوهات ثم حاول مرة أخرى.",
	"Check the method, path, matchers, response status, content type, delay, headers and scenarios, then try again.":
		"تحقق من الطريقة والمسار والمطابقات ورمز الاستجابة ونوع المحتوى والتأخير والترويسات والسيناريوهات ثم حاول مرة أخرى.",
	"Request matchers": "مطابقات الطلب",
	"Optional equals checks on query parameters and ordinary request headers. Leave empty to match any request for the method and path. Cookie, Host and Authorization cannot be matched. At most 8 of each.":
		"فحوصات تساوٍ اختيارية على معاملات الاستعلام وترويسات الطلب العادية. اتركها فارغة لمطابقة أي طلب للطريقة والمسار. لا يمكن مطابقة Cookie أو Host أو Authorization. بحد أقصى ٨ لكل نوع.",
	"Query matchers": "مطابقات الاستعلام",
	"Header matchers": "مطابقات الترويسة",
	"Query name {number}": "اسم الاستعلام {number}",
	"Query value {number}": "قيمة الاستعلام {number}",
	"Remove query matcher {number}": "إزالة مطابقة الاستعلام {number}",
	"Add query matcher": "إضافة مطابقة استعلام",
	"Matcher header name {number}": "اسم ترويسة المطابقة {number}",
	"Matcher header value {number}": "قيمة ترويسة المطابقة {number}",
	"Remove header matcher {number}": "إزالة مطابقة الترويسة {number}",
	"Add header matcher": "إضافة مطابقة ترويسة",
	"A mock can have at most 8 query matchers and 8 header matchers.":
		"يمكن أن تحتوي المحاكاة على ٨ مطابقات استعلام و٨ مطابقات ترويسة كحد أقصى.",
	Query: "استعلام",
	Header: "ترويسة",
	"Response delay must be a whole number from 0 to 10,000 milliseconds.":
		"يجب أن يكون تأخير الاستجابة عددًا صحيحًا من 0 إلى ١٠٬٠٠٠ مللي ثانية.",
	"Later responses": "استجابات لاحقة",
	"Optional later responses for the same method and path. The first match uses the fields above; later matches walk these steps and then repeat the last one. At most 16 steps including the first. Saving resets the match counter.":
		"استجابات لاحقة اختيارية لنفس الطريقة والمسار. يستخدم أول تطابق الحقول أعلاه؛ ثم تسير التطابقات اللاحقة على هذه الخطوات وتكرر الأخيرة. بحد أقصى ١٦ خطوة بما فيها الأولى. الحفظ يعيد عدّاد التطابق.",
	"Step {number}": "الخطوة {number}",
	"Remove step {number}": "إزالة الخطوة {number}",
	"Add later response": "إضافة استجابة لاحقة",
	"Sequential steps": "خطوات متسلسلة",
	"Matches so far": "التطابقات حتى الآن",
	"A mock can have at most 16 sequential response steps.":
		"يمكن أن تحتوي المحاكاة على ١٦ خطوة استجابة متسلسلة كحد أقصى.",
	"Each scenario delay must be a whole number from 0 to 10,000 milliseconds.":
		"يجب أن يكون تأخير كل سيناريو عددًا صحيحًا من 0 إلى ١٠٬٠٠٠ مللي ثانية.",
	"Each scenario body must be 4,096 bytes or less.": "يجب ألا يتجاوز محتوى كل سيناريو ٤٬٠٩٦ بايت.",
	"This environment is no longer available or your access has changed.":
		"لم تعد هذه البيئة متاحة أو تغيرت صلاحية وصولك إليها.",
	"This mock is no longer available or your access has changed. Cancel to refresh.":
		"لم تعد هذه المحاكاة متاحة أو تغيرت صلاحية وصولك إليها. ألغِ التعديل لتحديث البيانات.",
	"Unable to update API mocks. Try again.": "تعذر تحديث محاكاة واجهات البرمجة. حاول مرة أخرى.",
	"Unable to load API mocks. Try again.": "تعذر تحميل محاكاة واجهات البرمجة. حاول مرة أخرى.",
	History: "السجل",
	"Mock history for {method} {path}": "سجل محاكاة {method} {path}",
	"Up to 20 prior configurations are kept after updates. Fixtures do not include history.":
		"يُحتفظ بما يصل إلى ٢٠ إعدادًا سابقًا بعد التحديثات. لا تتضمن ملفات المحاكاة السجل.",
	"No prior configurations yet.": "لا توجد إعدادات سابقة بعد.",
	"View prior response": "عرض الاستجابة السابقة",
	"Restoring…": "جارٍ الاستعادة…",
	"Prior mock configuration restored.": "تمت استعادة إعداد المحاكاة السابق.",
	"Unable to load mock history. Try again.": "تعذر تحميل سجل المحاكاة. حاول مرة أخرى.",
	"The response body must be 4,096 bytes or less.": "يجب ألا يتجاوز محتوى الاستجابة ٤٬٠٩٦ بايت.",
	"This response status requires an empty body.": "يتطلب رمز الاستجابة هذا محتوى فارغًا.",
	"Mock created. Requests matching its method and path will receive this response.":
		"تم إنشاء المحاكاة. ستتلقى الطلبات المطابقة للطريقة والمسار هذه الاستجابة.",
	"Mock created. Requests matching its method, path and matchers will receive this response.":
		"تم إنشاء المحاكاة. ستتلقى الطلبات المطابقة للطريقة والمسار والمطابقات هذه الاستجابة.",
	"Mock updated. Matching requests will use the new response.":
		"تم تحديث المحاكاة. ستستخدم الطلبات المطابقة الاستجابة الجديدة.",
	"Mock deleted. Matching requests now receive the default response.":
		"تم حذف المحاكاة. تتلقى الطلبات المطابقة الآن الاستجابة الافتراضية.",
	"Capture ID": "معرّف السجل",
	"Source domain": "نطاق المصدر",
	"Copy capture ID": "نسخ معرّف السجل",
	"Copy source domain": "نسخ نطاق المصدر",
	"Environment ID": "معرّف البيئة",
	"Copy environment ID": "نسخ معرّف البيئة",
	"Environment API base": "عنوان واجهة برمجة البيئة",
	"Copy environment API base": "نسخ عنوان واجهة برمجة البيئة",
	Copy: "نسخ",
	"{field} copied.": "تم نسخ {field}.",
	"Could not copy. Select the value and copy it manually.": "تعذر النسخ. حدّد القيمة وانسخها يدويًا.",
	"Copy controls require HTTPS or localhost. Select the value to copy it manually.":
		"تتطلب أزرار النسخ اتصال HTTPS أو المضيف المحلي. حدّد القيمة لنسخها يدويًا.",
	"Capture listeners may use different addresses and ports from the API. Ask your administrator for the listener address and TLS settings.":
		"قد تستخدم منافذ الاستقبال عناوين ومنافذ تختلف عن واجهة البرمجة. اطلب من المدير عنوان الاستقبال وإعدادات TLS.",
	"For HTTP captures, select this environment using the request header:":
		"لالتقاط طلبات HTTP، حدد هذه البيئة باستخدام ترويسة الطلب:",
	"For the email and SMS JSON examples and webhook capture, send the developer credential as a bearer token:":
		"لأمثلة البريد الإلكتروني والرسائل النصية بصيغة JSON واستقبال طلبات الويب، أرسل بيانات اعتماد المطور كرمز Bearer:",
	SMTP: "SMTP",
	"HTTP API": "واجهة HTTP",
	"Use the SMTP listener address and port in your application.": "استخدم عنوان استقبال SMTP ومنفذه في تطبيقك.",
	"Choose the listener's configured connection mode: plain, STARTTLS or TLS.":
		"اختر وضع الاتصال المُعد للاستقبال: اتصال عادي أو STARTTLS أو TLS.",
	"Add up to 10 application metadata headers, with names up to 20 characters and values up to 80. For example:":
		"أضف حتى ١٠ ترويسات لبيانات التطبيق الوصفية؛ يمكن أن تتكون الأسماء من ٢٠ محرفًا والقيم من ٨٠ محرفًا. مثلًا:",
	"These headers remain in the captured raw email.": "تبقى هذه الترويسات في البريد الخام المستقبَل.",
	"SMTP captures use the server's configured default environment. Ask an administrator to select it.":
		"تستخدم رسائل SMTP البيئة الافتراضية المُعدّة في الخادم. اطلب من المدير اختيارها.",
	"Send JSON to the email listener:": "أرسل JSON إلى منفذ استقبال البريد الإلكتروني:",
	"Send JSON to the SMS listener:": "أرسل JSON إلى منفذ استقبال الرسائل النصية:",
	"Example request body": "مثال لمحتوى الطلب",
	"Send an HTTP request to any path on the webhook listener to capture it.":
		"أرسل طلب HTTP إلى أي مسار في منفذ استقبال إشعارات الويب لالتقاطه.",
	"Read captures": "قراءة البيانات المستقبلة",
	"Spam analysis sends the complete email, including attachments, to the configured analysis service. The service may be local or external.":
		"يرسل تحليل الرسائل المزعجة البريد الإلكتروني كاملًا، بما فيه المرفقات، إلى خدمة التحليل المُعدّة. قد تكون الخدمة محلية أو خارجية.",
	"The service reports matching rules. Rules and scores depend on its configuration.":
		"تعرض الخدمة القواعد المطابقة، وتعتمد القواعد والدرجات على إعداداتها.",
	"Results depend on the analysis service and its configuration. Ask your administrator if a result looks wrong.":
		"تعتمد النتائج على خدمة التحليل وإعداداتها. اسأل المدير إذا بدت النتيجة غير صحيحة.",
	"Ask your administrator for information about the configured rules.": "اطلب من المدير معلومات عن القواعد المُعدّة.",
	"Email (SMTP)": "البريد الإلكتروني (SMTP)",
	"For SMTP, configure": "لالتقاط البريد عبر SMTP، اضبط",
	"on the server and restart it. Without a configured ID, captures go to the default environment.":
		"على الخادم ثم أعد تشغيله. بدون معرّف محدد، تُحفظ البيانات في البيئة الافتراضية.",
	Use: "استخدم",
	"as the username and the issued credential as the password.":
		"اسمًا للمستخدم، وبيانات الاعتماد المُصدرة كلمة مرور.",
	"If your client requires the same value for both fields, use the full credential for each.":
		"إذا كان العميل يتطلب القيمة نفسها في الحقلين، فاستخدم بيانات الاعتماد الكاملة في كليهما.",
	Set: "اضبط",
	"When using separate settings, leave": "عند استخدام إعدادات منفصلة، اترك",
	"unset; a URL overrides them and an empty value can fail.":
		"غير محدد؛ يتجاوز الرابط تلك الإعدادات وقد تفشل القيمة الفارغة.",
	"alone does not require TLS. To require STARTTLS, trust the listener's certificate and use a URL with":
		"لا يفرض TLS وحده. لفرض STARTTLS، اجعل شهادة المستقبِل موثوقة واستخدم رابطًا يتضمن",
	"HTTP captures": "استقبال HTTP",
	"For HTTP captures, set": "لاستقبال HTTP، اضبط",
	"to this environment ID.": "على معرّف هذه البيئة.",
	"Send a multipart request to the email API listener at":
		"أرسل طلبًا متعدد الأجزاء إلى منفذ واجهة البريد عبر المسار",
	"For a prebuilt MIME message, send to": "لرسالة MIME مُعدّة مسبقًا، أرسل إلى",
	"with to and message form fields.": "مع حقلي النموذج to وmessage.",
	"Use HTTP Basic authentication with username api and an environment-scoped developer credential as the password.":
		"استخدم مصادقة HTTP الأساسية باسم المستخدم api وبيانات اعتماد مطور مخصصة للبيئة كلمة مرور.",
	"Messages are captured without delivery. Templates, scheduling and tracking are not supported.":
		"تُلتقط الرسائل دون إرسالها. القوالب والجدولة والتتبع غير مدعومة.",
	"Send one message to": "أرسل رسالة واحدة إلى",
	"or a batch to": "أو مجموعة رسائل إلى",
	"on the email API listener.": "على منفذ واجهة البريد.",
	"Select this environment with the HTTP capture header or the configured default.":
		"حدد هذه البيئة بترويسة الالتقاط عبر HTTP أو البيئة الافتراضية المهيأة.",
	"Set the environment-scoped developer credential in": "ضع بيانات اعتماد المطور المخصصة للبيئة في",
	"Messages are captured locally. Check each batch result for errors; templates and tracking are not supported yet.":
		"تُلتقط الرسائل محليًا. تحقق من أخطاء كل نتيجة في المجموعة؛ القوالب والتتبع غير مدعومين بعد.",
	"Use an environment-scoped developer credential as the SMS token. The client sends it in X-API-Key.":
		"استخدم بيانات اعتماد مطور مخصصة للبيئة رمزًا للرسائل؛ يرسلها العميل في الترويسة X-API-Key.",
	"The client supplies no sender. DevLab ignores its username and captures messages without sending SMS.":
		"لا يحدد العميل مرسلًا. يتجاهل DevLab اسم المستخدم ويلتقط الرسائل دون إرسالها.",
	"Open workspace does not check the SMS token. Use a test value if the application requires one.":
		"لا تتحقق مساحة العمل المفتوحة من رمز الرسائل. استخدم قيمة اختبار إذا تطلبها التطبيق.",
	"Use an environment-scoped developer credential as the SMS token.":
		"استخدم بيانات اعتماد مطور مخصصة للبيئة رمزًا للرسائل.",
	"If the application cannot send an environment header, set": "إذا تعذّر على التطبيق إرسال ترويسة البيئة، فاضبط",
	"to this environment ID on DevLab and restart it.": "على معرّف هذه البيئة في DevLab ثم أعد تشغيله.",
	"This default also applies to SMTP and HTTP captures that do not select an environment.":
		"ينطبق هذا الإعداد الافتراضي أيضًا على رسائل SMTP وطلبات HTTP التي لا تحدد بيئة.",
	"Read captures in CI": "قراءة البيانات في CI",
	Append: "أضف",
	or: "أو",
	"to the API base.": "إلى عنوان واجهة البرمجة.",
	"to the API base and use a bearer credential. Credentials expire after the selected lifetime.":
		"إلى عنوان واجهة البرمجة واستخدم بيانات اعتماد Bearer. تنتهي صلاحيتها بعد المدة المحددة.",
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
	"Check a JSON schema": "فحص مخطط JSON",
	"Check the captured body against supported JSON Schema 2020-12 keywords. References are not fetched.":
		"افحص المحتوى المستقبَل باستخدام الكلمات المدعومة من JSON Schema 2020-12. لا تُجلب المراجع الخارجية.",
	"Supports types, properties, required fields, items, scalar choices, and size and number limits. Patterns, formats, and combinations are unavailable.":
		"يدعم الأنواع والخصائص والحقول المطلوبة والعناصر والخيارات البسيطة وحدود الأحجام والأرقام. الأنماط والتنسيقات والدمج غير مدعومة.",
	"Captured bodies must be at most 64 KiB.": "يجب ألا يزيد حجم المحتوى المستقبَل عن 64 كيبوبايت.",
	"JSON schema": "مخطط JSON",
	"Check schema": "فحص المخطط",
	"Body matches the schema.": "المحتوى يطابق المخطط.",
	"Body does not match the schema.": "المحتوى لا يطابق المخطط.",
	"Enter a valid, supported JSON schema.": "أدخل مخطط JSON صالحًا ومدعومًا.",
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
	"Check a header": "فحص ترويسة",
	"Header names ignore case. A value matches if any captured value matches exactly.":
		"لا يميّز اسم الترويسة بين الأحرف الكبيرة والصغيرة. تتطابق القيمة إذا طابقت إحدى القيم المستقبلة تمامًا.",
	"Host checks use the recorded request authority when available; older captures may not have it.":
		"يستخدم فحص Host عنوان الطلب المسجّل عند توفره؛ وقد لا يتوفر في الطلبات القديمة.",
	"These headers cannot be checked:": "لا يمكن فحص الترويسات التالية:",
	"Header name": "اسم الترويسة",
	"Compare an exact value": "مقارنة قيمة مطابقة تمامًا",
	"Expected header value": "قيمة الترويسة المتوقعة",
	"Check header": "فحص الترويسة",
	"Header matches.": "الترويسة متطابقة.",
	"Header is missing.": "الترويسة غير موجودة.",
	"Header value does not match.": "قيمة الترويسة غير متطابقة.",
	"Enter a valid header name and value. Credential headers cannot be checked.":
		"أدخل اسم ترويسة وقيمة صالحين. لا يمكن فحص ترويسات بيانات الاعتماد.",
	"The captured headers are not supported for this check.": "الترويسات المستقبلة غير مدعومة لهذا الفحص.",
	"Header check is busy. Try again shortly.": "فحص الترويسة مشغول. حاول مرة أخرى بعد قليل.",
	"Check a signature": "فحص التوقيع",
	"Check one HMAC-SHA256 signature against the captured body.": "تحقق من توقيع HMAC-SHA256 مقابل المحتوى المستقبَل.",
	"The test secret is sent to this workspace, then cleared from this form.":
		"تُرسل القيمة السرية للاختبار إلى مساحة العمل هذه، ثم تُمسح من النموذج.",
	"Signature header": "ترويسة التوقيع",
	"Request authority": "جهة الطلب",
	"Escaped path": "المسار المُرمّز",
	"Signature encoding": "ترميز التوقيع",
	Hexadecimal: "سداسي عشري",
	"Base64 (standard, padded)": "Base64 (قياسي مع حشو)",
	"Signature prefix (optional)": "بادئة التوقيع (اختياري)",
	"Test secret": "القيمة السرية للاختبار",
	"Check signature": "فحص التوقيع",
	"Signature matches.": "التوقيع متطابق.",
	"Signature header is missing.": "ترويسة التوقيع غير موجودة.",
	"Signature does not match.": "التوقيع غير متطابق.",
	"Enter a valid signature header, prefix, and test secret.": "أدخل ترويسة توقيع وبادئة وقيمة سرية صالحة للاختبار.",
	"The captured request is not supported for this signature check.": "الطلب المستقبَل غير مدعوم لفحص التوقيع هذا.",
	"Signature check is busy. Try again shortly.": "فحص التوقيع مشغول. حاول مرة أخرى بعد قليل.",
	Appearance: "المظهر",
	"Appearance: {mode}": "المظهر: {mode}",
	"Change appearance": "تغيير المظهر",
	Light: "فاتح",
	Dark: "داكن",
	System: "حسب الجهاز",
	"Sign out": "تسجيل الخروج",
	"Signed out. Reload to sign in again.": "تم تسجيل الخروج. أعد تحميل الصفحة لتسجيل الدخول مجددًا.",
	"Sign in again": "تسجيل الدخول مجددًا",
	"Could not confirm sign-out. Sign in again to continue.": "تعذّر تأكيد تسجيل الخروج. سجّل الدخول مجددًا للمتابعة.",
	"Unable to sign out. Please try again.": "تعذر تسجيل الخروج. حاول مرة أخرى.",
	"About MIM DevLab": "حول MIM DevLab",
	"Database size": "حجم قاعدة البيانات",
	"RAM usage": "استخدام الذاكرة",
	"Up since": "مدة التشغيل",
	"Simulate random SMTP failures and response codes to test application recovery.":
		"حاكِ أخطاء SMTP العشوائية ورموز الاستجابة لاختبار تعافي التطبيق.",
	"API documentation": "توثيق واجهة البرمجة",
	"Enable browser notifications": "تفعيل إشعارات المتصفح",
	"Enable notifications": "تفعيل الإشعارات",
	"Disable mailbox notifications": "إيقاف إشعارات صندوق الوارد",
	"OTP notifications": "إشعارات رموز التحقق",
	"Receive codes from captured email and SMS for the environment selected in the top bar.":
		"استلم الرموز من البريد والرسائل النصية المستقبلة للبيئة المحددة في الشريط العلوي.",
	"Select a project environment in the top bar to manage OTP notifications.":
		"حدد بيئة مشروع في الشريط العلوي لإدارة إشعارات رموز التحقق.",
	On: "مفعّلة",
	Off: "متوقفة",
	"Status unavailable": "الحالة غير متاحة",
	"Receive codes from captured email and SMS in this environment, including while the app is closed. Your browser's push service delivers the encrypted alert; codes may appear on your lock screen. Enabling a different environment replaces this one.":
		"استقبل رموز البريد الإلكتروني والرسائل النصية المستقبلة في هذه البيئة، حتى عند إغلاق التطبيق. توصل خدمة الإشعارات في المتصفح التنبيه مشفرًا؛ وقد تظهر الرموز على شاشة القفل. يؤدي تفعيل بيئة أخرى إلى استبدال هذه البيئة.",
	"Notifications require a secure connection and a supported browser. On iPhone or iPad, add the app to your Home Screen first.":
		"تتطلب الإشعارات اتصالًا آمنًا ومتصفحًا يدعمها. على iPhone أو iPad، أضف التطبيق أولًا إلى الشاشة الرئيسية.",
	"Background notifications are not configured. Contact your administrator.":
		"لم تُضبط إشعارات الخلفية. تواصل مع مدير النظام.",
	"Enable OTP notifications": "تفعيل إشعارات رموز التحقق",
	"Disable OTP notifications": "إيقاف إشعارات رموز التحقق",
	"Alerts are best effort. New sends stop at sign-out, session expiry, or server restart; an alert already queued may arrive briefly afterward. Manage device permission in system settings.":
		"يُبذل أقصى جهد لتوصيل التنبيهات. يتوقف إرسال التنبيهات الجديدة عند تسجيل الخروج أو انتهاء الجلسة أو إعادة تشغيل الخادم؛ وقد يصل تنبيه أُرسل سابقًا بعد ذلك بوقت قصير. أدر إذن الجهاز من إعدادات النظام.",
	"Unable to load notification settings. Refresh and try again.":
		"تعذر تحميل إعدادات الإشعارات. حدّث الصفحة وحاول مرة أخرى.",
	"This device is no longer subscribed. Disable alerts here, then enable them again.":
		"لم يعد هذا الجهاز مشتركًا. أوقف التنبيهات هنا ثم فعّلها مرة أخرى.",
	"Unable to check this device's subscription. Disable alerts here, then enable them again.":
		"تعذر التحقق من اشتراك هذا الجهاز. أوقف التنبيهات هنا ثم فعّلها مرة أخرى.",
	"Allow notifications in your browser or device settings to continue.":
		"اسمح بالإشعارات في إعدادات المتصفح أو الجهاز للمتابعة.",
	"Environment changed. Select it again to enable alerts.": "تغيّرت البيئة. اخترها مرة أخرى لتفعيل التنبيهات.",
	"OTP notifications are enabled for this environment and session.":
		"فُعّلت إشعارات رموز التحقق لهذه البيئة والجلسة.",
	"Unable to enable notifications. Check device permission and try again.":
		"تعذر تفعيل الإشعارات. تحقّق من إذن الجهاز وحاول مرة أخرى.",
	"OTP notifications are off on this device.": "أُوقفت إشعارات رموز التحقق على هذا الجهاز.",
	"Server alerts are off. Check device settings for any remaining alerts.":
		"أُوقفت تنبيهات الخادم. تحقّق من إعدادات الجهاز لإزالة أي تنبيهات متبقية.",
	"Could not turn off server alerts. Check your connection and try again.":
		"تعذر إيقاف تنبيهات الخادم. تحقّق من الاتصال وحاول مرة أخرى.",
	"Notifications are being updated in another tab. Try again.":
		"تجري معالجة الإشعارات في علامة تبويب أخرى. حاول مرة أخرى.",
	"Notification settings changed in another tab. Check the selected environment.":
		"تغيّرت إعدادات الإشعارات في علامة تبويب أخرى. تحقّق من البيئة المحددة.",
	"Unable to check current notification settings. Check your connection and try again.":
		"تعذر التحقق من إعدادات الإشعارات الحالية. تحقّق من الاتصال وحاول مرة أخرى.",
	"Could not confirm whether alerts were enabled. Check your connection and try again.":
		"تعذر تأكيد تفعيل التنبيهات. تحقّق من الاتصال وحاول مرة أخرى.",
	"Device notification settings may be out of sync. Disable alerts here, then enable them again.":
		"قد لا تتطابق إعدادات إشعارات الجهاز. أوقف التنبيهات هنا ثم فعّلها مرة أخرى.",
	"This browser cannot coordinate notification changes between tabs. Use one tab at a time.":
		"يتعذر على هذا المتصفح تنسيق تغييرات الإشعارات بين علامات التبويب. استخدم علامة واحدة في كل مرة.",
	"MIM DevLab UI settings": "إعدادات واجهة MIM DevLab",
	"Web UI preferences, message options, and related local controls.":
		"تفضيلات واجهة الويب وخيارات الرسائل والتحكم المحلي ذي الصلة.",
	"MIM DevLab settings": "إعدادات MIM DevLab",
	"Web UI": "واجهة الويب",
	"MIM DevLab theme": "سمة MIM DevLab",
	"Auto (detect from browser)": "تلقائي (من المتصفح)",
	"Light theme": "السمة الفاتحة",
	"Dark theme": "السمة الداكنة",
	"Timezone (for date searches)": "المنطقة الزمنية (لبحث التواريخ)",
	"Select a timezone...": "اختر منطقة زمنية...",
	"Use auto-generated tag colors": "استخدام ألوان وسوم مولّدة تلقائيًا",
	"Show HTML check message tab": "إظهار تبويب فحص HTML",
	"Show link check message tab": "إظهار تبويب فحص الروابط",
	"Show spam check message tab": "إظهار تبويب فحص الرسائل المزعجة",
	"Skip Delete all & Mark all read confirmation dialogs":
		"تخطّي مربعات تأكيد «حذف الكل» و«تعليم جميع الرسائل كمقروءة»",
	"Skip Mark all read confirmation dialogs": "تخطّي مربعات تأكيد «تعليم جميع الرسائل كمقروءة»",
	"Message release": "إصدار الرسائل",
	"Default release address(es)": "عناوين الإصدار الافتراضية",
	'You can designate the default "send to" addresses here, which will automatically populate the field in the message release dialog. This setting applies only to your browser. If this field is left empty, it will revert to the original recipients of the message.':
		"يمكنك تعيين عناوين «إرسال إلى» الافتراضية هنا، فتُملأ تلقائيًا في مربع حوار إصدار الرسالة. ينطبق هذا الإعداد على متصفحك فقط. إذا تُرك الحقل فارغًا، يُعاد إلى المستلمين الأصليين للرسالة.",
	"Enter email addresses...": "أدخل عناوين البريد الإلكتروني...",
	"Invalid email address": "عنوان بريد إلكتروني غير صالح",
	Chaos: "الفوضى",
	"Response code": "رمز الاستجابة",
	"is the SMTP error code returned by the server if this error is triggered. Error codes must range between 400 and 599.":
		"هو رمز خطأ SMTP الذي يعيده الخادم عند تفعيل هذا الخطأ. يجب أن تكون رموز الخطأ بين 400 و 599.",
	"Error probability": "احتمال الخطأ",
	"is the % chance that the error will occur per message delivery, where 0(%) is disabled and 100(%) will always trigger. A probability of 50 will trigger on approximately 50% of messages received.":
		"هو نسبة احتمال حدوث الخطأ لكل تسليم رسالة، حيث 0(%) معطّل و 100(%) يفعّل دائمًا. احتمال 50 يفعّل على نحو 50% من الرسائل المستلمة.",
	"Trigger:": "المُحفِّز:",
	"Trigger an error response based on the sender (From / Sender).":
		"فعّل استجابة خطأ بناءً على المُرسِل (From / Sender).",
	"Trigger an error response based on the recipients (To, Cc, Bcc).":
		"فعّل استجابة خطأ بناءً على المستلمين (To، Cc، Bcc).",
	"Trigger an authentication error response. Note that SMTP authentication must be configured too.":
		"فعّل استجابة خطأ مصادقة. ملاحظة: يجب ضبط مصادقة SMTP أيضًا.",
	"Error probability ({pct}%)": "احتمال الخطأ ({pct}%)",
	"Update Chaos": "تحديث الفوضى",
	Close: "إغلاق",
	"Some settings, errors and legacy pages are available in English only.":
		"بعض الإعدادات ورسائل الخطأ والصفحات القديمة متاحة باللغة الإنجليزية فقط.",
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
	"Service credentials": "بيانات اعتماد الخدمة",
	"Credentials are limited to this environment and can last up to one year.":
		"تقتصر بيانات الاعتماد على هذه البيئة ويمكن أن تصل مدتها إلى سنة واحدة.",
	"Credential name": "اسم بيانات الاعتماد",
	Role: "الدور",
	"Lifetime (minutes)": "مدة الصلاحية (بالدقائق)",
	"Issue credential": "إصدار بيانات الاعتماد",
	"Issuing another credential will replace the displayed secret. Continue?":
		"سيؤدي إصدار بيانات اعتماد أخرى إلى استبدال السر المعروض. هل تريد المتابعة؟",
	"Wait for credential issuance to finish before leaving.": "انتظر حتى يكتمل إصدار بيانات الاعتماد قبل المغادرة.",
	"Wait for sign-out to finish before leaving.": "انتظر حتى يكتمل تسجيل الخروج قبل المغادرة.",
	"Credential issuance could not be confirmed. Leave before reviewing the list and saving any displayed secret?":
		"تعذّر تأكيد إصدار بيانات الاعتماد. هل تريد المغادرة قبل مراجعة القائمة وحفظ أي سر معروض؟",
	"This action may clear the displayed credential. Continue?":
		"قد يؤدي هذا الإجراء إلى مسح بيانات الاعتماد المعروضة. هل تريد المتابعة؟",
	"Copy this credential now.": "انسخ بيانات الاعتماد الآن.",
	"It will not be shown again.": "لن تظهر مرة أخرى.",
	"New service credential": "بيانات اعتماد الخدمة الجديدة",
	"SMTP username:": "اسم مستخدم SMTP:",
	"Use this credential as the password.": "استخدم بيانات الاعتماد هذه كلمة مرور.",
	"No credentials for this environment.": "لا توجد بيانات اعتماد لهذه البيئة.",
	Expires: "تنتهي الصلاحية في",
	Revoked: "أُلغيَت",
	Revoke: "إلغاء",
	"Expiration unavailable": "تاريخ انتهاء الصلاحية غير متاح",
	"Revoke credential {name}": "إلغاء بيانات اعتماد {name}",
	"Revoke the credential “{name}”?": "هل تريد إلغاء بيانات الاعتماد «{name}»؟",
	"Unable to load credentials.": "تعذّر تحميل بيانات الاعتماد.",
	"Unable to issue the credential. Check the name and lifetime.":
		"تعذّر إصدار بيانات الاعتماد. تحقّق من الاسم ومدة الصلاحية.",
	"Unable to revoke the credential.": "تعذّر إلغاء بيانات الاعتماد.",
	"Reload credentials": "إعادة تحميل بيانات الاعتماد",
	"The credential below was issued earlier.": "بيانات الاعتماد أدناه صدرت سابقًا.",
	"Credential is revoked.": "تم إلغاء بيانات الاعتماد.",
	"Could not confirm whether the credential was issued. Its one-time secret cannot be recovered. Review the refreshed list and revoke any unwanted credential before issuing another.":
		"تعذّر تأكيد إصدار بيانات الاعتماد. لا يمكن استعادة السر الذي يُعرض مرة واحدة. راجع القائمة المحدّثة وألغِ أي بيانات اعتماد غير مرغوبة قبل إصدار أخرى.",
	"Could not confirm whether the credential was issued. Its one-time secret cannot be recovered. Reload the list and revoke any unwanted credential before issuing another.":
		"تعذّر تأكيد إصدار بيانات الاعتماد. لا يمكن استعادة السر الذي يُعرض مرة واحدة. أعد تحميل القائمة وألغِ أي بيانات اعتماد غير مرغوبة قبل إصدار أخرى.",
	"Credential issued, but the list could not be refreshed. Copy it now, then reload the list.":
		"تم إصدار بيانات الاعتماد، لكن تعذّر تحديث القائمة. انسخها الآن، ثم أعد تحميل القائمة.",
	"Could not confirm whether the credential was revoked. Reload the list before retrying.":
		"تعذّر تأكيد إلغاء بيانات الاعتماد. أعد تحميل القائمة قبل المحاولة مجددًا.",
	"Could not confirm whether the credential was revoked. Review the refreshed list before retrying.":
		"تعذّر تأكيد إلغاء بيانات الاعتماد. راجع القائمة المحدّثة قبل المحاولة مجددًا.",
	"Credential revoked, but the list could not be refreshed. Reload the list.":
		"أُلغيت بيانات الاعتماد، لكن تعذّر تحديث القائمة. أعد تحميل القائمة.",
	"Automatic cleanup": "التنظيف التلقائي",
	"Set 0 to disable cleanup, or choose an age from 1 hour to 365 days. Older email, SMS, and webhooks in this environment may be deleted within a minute.":
		"أدخل 0 لإيقاف التنظيف، أو اختر مدة من ساعة واحدة إلى 365 يومًا. قد تُحذف رسائل البريد والرسائل النصية وإشعارات الويب الأقدم في هذه البيئة خلال دقيقة.",
	"Keep records for (hours)": "الاحتفاظ بالسجلات لمدة (بالساعات)",
	"Save retention": "حفظ مدة الاحتفاظ",
	"Cleanup settings saved.": "تم حفظ إعدادات التنظيف.",
	"Enter 0 to disable or an age from 1 to 8,760 hours.": "أدخل 0 للإيقاف أو مدة من ساعة إلى 8,760 ساعة.",
	"Unable to save cleanup settings. Check your access and try again.":
		"تعذّر حفظ إعدادات التنظيف. تحقّق من صلاحيتك وحاول مجددًا.",
	"Unable to load cleanup settings.": "تعذّر تحميل إعدادات التنظيف.",
	"Reload cleanup settings": "إعادة تحميل إعدادات التنظيف",
	"Could not confirm whether cleanup was saved. The current setting is shown. Review it before saving again.":
		"تعذّر تأكيد حفظ إعدادات التنظيف. يظهر الإعداد الحالي؛ راجعه قبل الحفظ مجددًا.",
	"A save was pending while you switched environments. The current setting is shown. Review it before saving again.":
		"كان هناك حفظ معلّق أثناء تغيير البيئة. يظهر الإعداد الحالي؛ راجعه قبل الحفظ مجددًا.",
	"Could not confirm the current cleanup setting. Reload it before saving again.":
		"تعذّر تأكيد إعداد التنظيف الحالي. أعد تحميله قبل الحفظ مجددًا.",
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
	"AMP source": "مصدر AMP",
	"AMP is shown as decoded source. It is not rendered or validated.":
		"يُعرض مصدر AMP بعد فك ترميزه فقط، ولا تتم معاينته أو التحقق من صحته.",
	"AMP source is unavailable. Download the raw email to inspect it.": "مصدر AMP غير متاح. نزّل البريد الأصلي لفحصه.",
	"Image text alternatives": "البدائل النصية للصور",
	"Checks HTML image attributes without loading images. Review whether each alternative is appropriate.":
		"يفحص سمات صور HTML دون تحميلها. راجع مدى ملاءمة كل بديل نصي.",
	"Some HTML was not inspected because it exceeded a limit. Results are incomplete.":
		"لم يُفحص بعض محتوى HTML لتجاوزه الحد المسموح. النتائج غير مكتملة.",
	"Images inspected": "الصور التي فُحصت",
	"Missing alt attribute": "سمة alt غير موجودة",
	"Empty alt attribute": "سمة alt فارغة",
	"Image positions without alt:": "مواضع الصور دون سمة alt:",
	"Image positions with empty alt:": "مواضع الصور ذات سمة alt الفارغة:",
	"Empty alt can be appropriate for decorative images. Positions follow parsed HTML order.":
		"قد تناسب سمة alt الفارغة الصور الزخرفية. تتبع المواضع ترتيب الصور في HTML بعد تحليله.",
	"Checking image alternatives…": "جارٍ فحص البدائل النصية للصور…",
	"Image check is busy. Try again shortly.": "فحص الصور مشغول. حاول مرة أخرى بعد قليل.",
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
	"New activity available. Refresh to view it.": "يتوفر نشاط جديد. حدّث لعرضه.",
	Refresh: "تحديث",
	"Message type": "نوع الرسالة",
	Channels: "القنوات",
	"Shared DevLab channel": "قناة DevLab مشتركة",
	"Email is a shared DevLab capture channel for this environment.":
		"البريد الإلكتروني قناة استقبال مشتركة في DevLab لهذه البيئة.",
	"SMS is a shared DevLab capture channel for this environment.":
		"الرسائل النصية قناة استقبال مشتركة في DevLab لهذه البيئة.",
	"Webhooks are a shared DevLab capture channel for this environment.":
		"إشعارات الويب قناة استقبال مشتركة في DevLab لهذه البيئة.",
	"Correlation timeline is a shared DevLab capability for this environment.":
		"الخط الزمني للربط قدرة مشتركة في DevLab لهذه البيئة.",
	"Shared DevLab correlation timeline": "الخط الزمني للربط في DevLab",
	"Showing captures for correlation ID": "عرض البيانات لمعرّف الربط",
	"in this environment only.": "في هذه البيئة فقط.",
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
	"Results can change while you browse. Refresh to see new activity.":
		"قد تتغير النتائج أثناء التصفح. حدّث لعرض النشاط الجديد.",
	"Enter a test run ID to see its captures.": "أدخل معرّف تشغيل الاختبار لعرض البيانات المرتبطة به.",
	"Enter a search term to search all channels.": "أدخل عبارة للبحث في جميع القنوات.",
	"No matching records.": "لا توجد سجلات مطابقة.",
	"No captured records yet.": "لا توجد بيانات مستقبلة بعد.",
	"No SMS captures yet.": "لا توجد رسائل نصية مستقبلة بعد.",
	"No webhook captures yet.": "لا توجد إشعارات ويب مستقبلة بعد.",
	"Connect an application to this environment to start capturing email, SMS, or webhooks.":
		"اربط تطبيقًا بهذه البيئة لبدء استقبال البريد ورسائل SMS وإشعارات الويب.",
	"Connect an application to this environment to start capturing SMS.":
		"اربط تطبيقًا بهذه البيئة لبدء استقبال الرسائل النصية.",
	"Connect an application to this environment to start capturing webhooks.":
		"اربط تطبيقًا بهذه البيئة لبدء استقبال إشعارات الويب.",
	"Try a different search term, or clear the query to browse recent captures.":
		"جرّب عبارة بحث أخرى، أو امسح الاستعلام لتصفح أحدث البيانات المستقبلة.",
	"Search across email, SMS, and webhooks for this environment.":
		"ابحث عبر البريد ورسائل SMS وإشعارات الويب لهذه البيئة.",
	"Use the correlation ID shared by related captures.": "استخدم معرّف الربط المشترك بين البيانات المرتبطة.",
	"Project and environment context is unchanged. Refresh to try again.":
		"سياق المشروع والبيئة لم يتغير. حدّث للمحاولة مرة أخرى.",
	"No records remain on this page. Use Previous to return.": "لم تعد توجد سجلات في هذه الصفحة. استخدم السابق للعودة.",
	Previous: "السابق",
	Next: "التالي",
	"Results: {count}": "النتائج: {count}",
	"Showing {shown} of {total} results.": "المعروض: {shown} من أصل {total} نتيجة.",
	"Load more {category} ({count} left)": "عرض المزيد من {category} (المتبقي: {count})",
	"Loaded {shown} results; last reported total: {total}.": "تم تحميل {shown} نتيجة؛ آخر إجمالي مُبلّغ عنه: {total}.",
	"Load more {category}": "عرض المزيد من {category}",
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
	"Download .eml": "تنزيل ملف .eml",
	"Open in email client (.eml)": "فتح في عميل البريد (.eml)",
	"How to open this email in Outlook or another client": "كيفية فتح هذا البريد في Outlook أو عميل آخر",
	"Open email in a client": "فتح البريد في عميل",
	"Search — from:, subject:, has:attachment": "بحث — from:، subject:، has:attachment",
	"Inspect and tools": "فحص وأدوات",
	"Message details": "تفاصيل الرسالة",
	"Verification & callbacks": "التحقق والاستدعاءات",
	"Record actions": "إجراءات السجل",
	"Record sections": "أقسام السجل",
	Activity: "النشاط",
	Details: "التفاصيل",
	AI: "الذكاء الاصطناعي",
	Delivery: "التسليم",
	Request: "الطلب",
	"{count} characters": "{count} حرفًا",
	"Delivery status": "حالة التسليم",
	"No queue or schedule is attached to this message.": "لا توجد قائمة انتظار أو جدولة مرتبطة بهذه الرسالة.",
	Yes: "نعم",
	Copied: "تم النسخ",
	"Select a message to read it.": "حدد رسالة لقراءتها.",
	"Choose a message from the list to open it in the reading pane.": "اختر رسالة من القائمة لفتحها في جزء القراءة.",
	"Download the .eml file with Open in email client.": "نزّل ملف .eml باستخدام «فتح في عميل البريد».",
	"Windows Outlook (classic): double-click the file, or choose Open with Outlook.":
		"Outlook على Windows (الكلاسيكي): انقر نقرًا مزدوجًا على الملف، أو اختر فتح باستخدام Outlook.",
	"New Outlook or Outlook on the web: drag the .eml onto the reading pane.":
		"Outlook الجديد أو Outlook على الويب: اسحب ملف .eml إلى لوحة القراءة.",
	"Apple Mail or Thunderbird: open or drag the .eml file.": "Apple Mail أو Thunderbird: افتح ملف .eml أو اسحبه.",
	"Gmail cannot open a local .eml directly; attach the file to a draft to yourself.":
		"لا يستطيع Gmail فتح ملف .eml محلي مباشرة؛ أرفق الملف في مسودة ترسلها لنفسك.",
	"The browser preview is not Outlook or Gmail fidelity. Open the .eml in a real client to verify rendering.":
		"معاينة المتصفح ليست مطابقة لـ Outlook أو Gmail. افتح ملف .eml في عميل حقيقي للتحقق من العرض.",
	"Browser-width preview only; email clients may render differently. Scroll horizontally if needed. Open the .eml in Outlook or another client for real fidelity.":
		"معاينة بعرض المتصفح فقط؛ قد تعرض عملاء البريد الشكل بشكل مختلف. مرّر أفقيًا عند الحاجة. افتح ملف .eml في Outlook أو عميل آخر للدقة الحقيقية.",
	Desktop: "سطح المكتب",
	Inspect: "فحص",
	Headers: "الترويسات",
	"HTML check": "فحص HTML",
	"Try again": "حاول مرة أخرى",
	"View headers": "عرض الترويسات",
	"Hide headers": "إخفاء الترويسات",
	"Email headers": "ترويسات البريد الإلكتروني",
	"Unsubscribe information": "معلومات إلغاء الاشتراك",
	"Only the first unsubscribe header is summarized. Addresses are text; DevLab does not contact them.":
		"يُلخَّص أول ترويسة لإلغاء الاشتراك فقط. تُعرض العناوين كنص، ولا يتصل بها DevLab.",
	"The header could not be fully interpreted. Results are incomplete; check the original headers.":
		"تعذّر تفسير الترويسة بالكامل. النتائج غير مكتملة؛ راجع الترويسات الأصلية.",
	"Recognized addresses": "العناوين المتعرّف عليها",
	"Some values are shortened. View the email headers for the full content.":
		"اختُصرت بعض القيم. اعرض ترويسات البريد للمحتوى الكامل.",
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
	"These are simulated callbacks, not email delivery confirmation.":
		"هذه طلبات استدعاء محاكاة وليست تأكيدًا لتسليم البريد الإلكتروني.",
	"No email callback activity was recorded.": "لم يُسجل نشاط لطلبات استدعاء البريد الإلكتروني.",
	"Simulated email events": "أحداث البريد الإلكتروني المحاكاة",
	"An administrator can approve event destinations for this environment. Events are simulated and do not send email.":
		"يمكن للمسؤول اعتماد وجهات الأحداث لهذه البيئة. الأحداث محاكاة ولا ترسل بريدًا إلكترونيًا.",
	"Open a captured email and view callback activity to check the outcome.":
		"افتح رسالة بريد ملتقطة واعرض نشاط طلبات الاستدعاء للتحقق من النتيجة.",
	"Each sequence represents one recipient and destination.": "يمثل كل تسلسل مستلمًا ووجهة واحدة.",
	"Recent attempts across the latest updated sequences:": "المحاولات الأخيرة في التسلسلات التي حُدثت مؤخرًا:",
	Processed: "تمت المعالجة",
	Deferred: "مؤجل",
	Bounced: "مرتجع",
	Dropped: "لم يُرسل",
	Opened: "فُتح",
	Clicked: "نُقر",
	"Spam report": "بلاغ بريد مزعج",
	Unsubscribed: "أُلغي الاشتراك",
	"Group unsubscribed": "أُلغي الاشتراك في المجموعة",
	"Group resubscribed": "أُعيد الاشتراك في المجموعة",
	Resubscribed: "أُعيد الاشتراك",
	Pending: "في الانتظار",
	"In progress": "قيد التنفيذ",
	Completed: "مكتمل",
	Stopped: "متوقف",
	"Waiting to start.": "في انتظار البدء.",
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
	"Long captures are limited to the first 16 KiB of selected content.":
		"تُرسل أول 16 كيبيبايت فقط من المحتوى المحدد في البيانات الطويلة.",
	"Only part of this capture was sent to the AI. The result may miss details.":
		"أُرسل جزء فقط من هذا الالتقاط إلى الذكاء الاصطناعي، وقد تفتقد النتيجة بعض التفاصيل.",
	"AI assistance": "مساعدة الذكاء الاصطناعي",
	"Unable to load AI options. Try again.": "تعذر تحميل خيارات الذكاء الاصطناعي. حاول مرة أخرى.",
	"No AI provider is configured. Ask an administrator to add one.":
		"لم يُضبط مزود للذكاء الاصطناعي. اطلب من المدير إضافة مزود.",
	"Configure AI providers": "إعداد مزودي الذكاء الاصطناعي",
	"AI providers": "مزودو الذكاء الاصطناعي",
	"Manage approved AI providers and models.": "أدر مزودي الذكاء الاصطناعي والنماذج المعتمدة.",
	"Choose the providers and models available for explicit AI requests.":
		"اختر المزودين والنماذج المتاحة لطلبات الذكاء الاصطناعي التي يبدأها المستخدم.",
	"Loading AI provider settings…": "جارٍ تحميل إعدادات مزودي الذكاء الاصطناعي…",
	"Unable to load AI provider settings. Try again.": "تعذر تحميل إعدادات مزودي الذكاء الاصطناعي. حاول مرة أخرى.",
	"Reload saved settings": "إعادة تحميل الإعدادات المحفوظة",
	"Reloading discards your unsaved changes.": "إعادة التحميل تلغي التغييرات غير المحفوظة.",
	"Discard unsaved AI provider changes?": "هل تريد تجاهل تغييرات مزودي الذكاء الاصطناعي غير المحفوظة؟",
	"Saving provider settings. Please wait.": "جارٍ حفظ إعدادات المزودين. يرجى الانتظار.",
	"AI provider settings saved. Connections have not been tested.": "حُفظت إعدادات المزودين. لم تُختبر الاتصالات بعد.",
	"These providers are managed by the server operator. Update the server configuration to change them.":
		"يدير مشغّل الخادم هؤلاء المزودين. حدّث إعدادات الخادم لتغييرهم.",
	"Saving approves these choices; it does not contact or test a provider.":
		"يعتمد الحفظ هذه الخيارات، ولا يتصل بالمزود أو يختبره.",
	"No approved providers yet": "لا يوجد مزودون معتمدون بعد",
	"Add a local or API provider to make its models available in the inbox.":
		"أضف مزودًا محليًا أو مزود واجهة برمجة لإتاحة نماذجه في صندوق الوارد.",
	"Provider {number}": "المزود {number}",
	"Remove provider {number}": "إزالة المزود {number}",
	"New provider": "مزود جديد",
	"Provider name": "اسم المزود",
	"Provider ID": "معرّف المزود",
	"Start with a lowercase letter; use lowercase letters, numbers, hyphens or underscores.":
		"ابدأ بحرف إنجليزي صغير، واستخدم حروفًا صغيرة أو أرقامًا أو شرطات أو شرطات سفلية.",
	"Provider type": "نوع المزود",
	Local: "محلي",
	API: "واجهة برمجة",
	"Base URL": "الرابط الأساسي",
	"Media links": "روابط الوسائط",
	"Declared content type (not verified)": "نوع المحتوى المصرّح به (غير متحقق منه)",
	"Sender not selected": "لم يتم اختيار المرسل",
	"Sender not supplied": "لم يُقدَّم المرسل",
	"Messaging Service ID": "معرّف خدمة الرسائل",
	"Sender service ID": "معرّف خدمة المُرسل",
	"Message ID": "معرّف الرسالة",
	"Links are captured for inspection; files are not downloaded.": "تم التقاط الروابط للفحص؛ لا يتم تنزيل الملفات.",
	"Credential environment variable (optional)": "متغير البيئة لبيانات الاعتماد (اختياري)",
	"Set the variable on the server before saving. Do not paste an API key here.":
		"اضبط المتغير على الخادم قبل الحفظ. لا تلصق مفتاح واجهة البرمجة هنا.",
	"Allow HTTP to a non-local host": "السماح باتصال HTTP بمضيف غير محلي",
	"HTTP sends selected content and any credential without encryption.":
		"يرسل HTTP المحتوى المحدد وأي بيانات اعتماد دون تشفير.",
	"Approved models": "النماذج المعتمدة",
	"Model {number}": "النموذج {number}",
	"Remove model {number}": "إزالة النموذج {number}",
	"Model ID": "معرّف النموذج",
	"Model name (optional)": "اسم النموذج (اختياري)",
	"Disable thinking for compatible vLLM models": "إيقاف التفكير لنماذج vLLM المتوافقة",
	"Add model": "إضافة نموذج",
	"Add provider": "إضافة مزود",
	"Save provider settings": "حفظ إعدادات المزودين",
	"Saving…": "جارٍ الحفظ…",
	"AI settings changed elsewhere. Reload saved settings before trying again.":
		"تغيرت إعدادات الذكاء الاصطناعي من مكان آخر. أعد تحميل الإعدادات المحفوظة قبل المحاولة مجددًا.",
	"An AI request is in progress. Try again when it finishes.": "يوجد طلب ذكاء اصطناعي قيد التنفيذ. حاول بعد انتهائه.",
	"Check the provider IDs, URLs, models and credential variables, then try again.":
		"تحقق من معرّفات المزودين والروابط والنماذج ومتغيرات بيانات الاعتماد، ثم حاول مرة أخرى.",
	"Unable to save AI provider settings. Try again.": "تعذر حفظ إعدادات المزودين. حاول مرة أخرى.",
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
	"Selected content may contain sensitive information. Send it only if you are allowed to share it with this provider.":
		"قد يحتوي المحتوى المحدد على معلومات حساسة. أرسله فقط إذا كان مسموحًا لك بمشاركته مع هذا المزود.",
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
	"Choose a capture from the list to inspect headers, recipients, and message content.":
		"اختر التقاطًا من القائمة لاستعراض الترويسات والمستلمين ومحتوى الرسالة.",
	Recipients: "المستلمون",
	"Enter a valid test run ID (letters, digits, dots, underscores, hyphens, or colons).":
		"أدخل معرّف تشغيل صالحًا باستخدام الأحرف الإنجليزية أو الأرقام أو النقطة أو الشرطة السفلية أو الشرطة أو النقطتين.",
	"Unable to load captured data.": "تعذر تحميل البيانات المستقبلة.",
	"Unable to load more search results.": "تعذر تحميل المزيد من نتائج البحث.",
	"Unable to load this record.": "تعذر تحميل هذا السجل.",
	"Page not found": "الصفحة غير موجودة",
	"Click here to continue": "انقر هنا للمتابعة",
	"Back to projects": "العودة إلى المشاريع",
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
	"Local accounts": "الحسابات المحلية",
	"Change my password": "تغيير كلمة المرور الخاصة بي",
	"Current password": "كلمة المرور الحالية",
	"New password": "كلمة المرور الجديدة",
	"Use 12–72 UTF-8 bytes. You will sign in again after changing it.":
		"استخدم كلمة مرور من 12 إلى 72 بايت بترميز UTF-8. ستسجّل الدخول مجددًا بعد تغييرها.",
	"Create a user": "إنشاء مستخدم",
	"Temporary password": "كلمة المرور المؤقتة",
	"Create user": "إنشاء مستخدم",
	"Usernames are lowercase; passwords use 12–72 UTF-8 bytes. Share the temporary password securely.":
		"تُكتب أسماء المستخدمين بأحرف إنجليزية صغيرة، وتتكون كلمات المرور من 12 إلى 72 بايت بترميز UTF-8. شارك كلمة المرور المؤقتة بطريقة آمنة.",
	Disabled: "معطّل",
	"Reset password": "إعادة تعيين كلمة المرور",
	"Reset password for {username}": "إعادة تعيين كلمة المرور للمستخدم {username}",
	"Disable {username}": "تعطيل المستخدم {username}",
	"Disable {username} and remove their group and project access?":
		"هل تريد تعطيل المستخدم {username} وإزالة صلاحياته في المجموعات والمشاريع؟",
	Disable: "تعطيل",
	"New temporary password for": "كلمة المرور المؤقتة الجديدة للمستخدم",
	Reset: "إعادة تعيين",
	"User created. Add them to a group and grant project access separately.":
		"تم إنشاء المستخدم. أضفه إلى مجموعة وامنحه صلاحية المشروع بشكل منفصل.",
	"User disabled and access removed.": "تم تعطيل المستخدم وإزالة صلاحياته.",
	"Password reset. The user must sign in again.":
		"تمت إعادة تعيين كلمة المرور. يجب على المستخدم تسجيل الدخول مجددًا.",
	"Unable to update the account. Please try again.": "تعذر تحديث الحساب. حاول مرة أخرى.",
	"Could not confirm the change. Refresh before trying again.":
		"تعذر تأكيد التغيير. حدّث الصفحة قبل المحاولة مرة أخرى.",
	"Unable to load users. Refresh and try again.": "تعذر تحميل المستخدمين. حدّث الصفحة وحاول مرة أخرى.",
	"User created, but the list could not be refreshed. Reload to see it.":
		"تم إنشاء المستخدم، لكن تعذر تحديث القائمة. أعد تحميل الصفحة لعرضه.",
	"User disabled, but the list could not be refreshed. Reload to see it.":
		"تم تعطيل المستخدم، لكن تعذر تحديث القائمة. أعد تحميل الصفحة لعرض التغيير.",
	"Username must use 3–64 lowercase letters, digits, dots, underscores or hyphens; password must be 12–72 bytes":
		"يجب أن يتكون اسم المستخدم من 3 إلى 64 حرفًا إنجليزيًا صغيرًا أو رقمًا أو نقطة أو شرطة سفلية أو شرطة، وأن تتكون كلمة المرور من 12 إلى 72 بايت.",
	"Username already exists": "اسم المستخدم موجود مسبقًا",
	"Local user not found": "المستخدم المحلي غير موجود",
	"Cannot disable the local administrator": "لا يمكن تعطيل مدير النظام المحلي",
	"Invalid credentials": "بيانات الاعتماد غير صحيحة",
	"Administrator access required": "تتطلب هذه العملية صلاحية مدير النظام",
	"Authentication required": "يجب تسجيل الدخول",
	"Invalid origin": "مصدر الطلب غير صالح",
	"Secure connection required": "يلزم اتصال آمن",
	"Invalid request": "الطلب غير صالح",
	"New message": "رسالة جديدة",
	"New mail from: {from}": "بريد جديد من: {from}",
	"[unknown]": "[غير معروف]",
	"[ no subject ]": "[ بلا موضوع ]",
	"[ Undisclosed recipients ]": "[ مستلمون غير مُفصح عنهم ]",
	"No messages in your mailbox": "لا توجد رسائل في صندوق البريد",
	"No SMS messages": "لا توجد رسائل نصية",
	"No webhook requests captured": "لا توجد طلبات ويب ملتقطة",
	"Loading messages...": "جارٍ تحميل الرسائل...",
	"No results for": "لا نتائج لـ",
	"Captured messages will appear here.": "ستظهر الرسائل الملتقطة هنا.",
	"Captured requests will appear here.": "ستظهر الطلبات الملتقطة هنا.",
	"Filter messages tagged with {tag}": "تصفية الرسائل ذات الوسم {tag}",
	"Search messages": "بحث في الرسائل",
	"Search requests": "بحث في الطلبات",
	"Search SMS": "بحث في الرسائل النصية",
	"Search webhooks": "بحث في إشعارات الويب",
	"Clear search": "مسح البحث",
	"SMS Search": "بحث الرسائل النصية",
	"Webhook Search": "بحث إشعارات الويب",
	"All SMS": "كل الرسائل النصية",
	"All Webhooks": "كل إشعارات الويب",
	"Total SMS": "إجمالي الرسائل النصية",
	Unread: "غير مقروءة",
	"Unread messages": "رسائل غير مقروءة",
	"Mark all read": "تعليم جميع الرسائل كمقروءة",
	"Delete all": "حذف الكل",
	"{count} result": "نتيجة {count}",
	"{count} results": "{count} نتائج",
	"no body": "بلا محتوى",
	"[ no message ]": "[ بلا رسالة ]",
	"Mark all messages as read?": "هل تريد تعليم جميع الرسائل كمقروءة؟",
	"This will mark {count} messages as read.": "سيؤدي هذا إلى تعليم {count} من الرسائل كمقروءة.",
	"Delete all messages?": "هل تريد حذف جميع الرسائل؟",
	"This will permanently delete {count} messages.": "سيؤدي هذا إلى حذف {count} من الرسائل نهائيًا.",
	Confirm: "تأكيد",
	"Mark read": "تعليم كمقروءة",
	"Mark unread": "تعليم كغير مقروءة",
	"Delete selected": "حذف المحدد",
	"Cancel selection": "إلغاء التحديد",
	Back: "رجوع",
	"Return to messages": "العودة إلى الرسائل",
	"Return to inbox": "العودة إلى صندوق الوارد",
	"Return to search": "العودة إلى البحث",
	"Release message": "إطلاق الرسالة",
	Release: "إطلاق",
	"Delete message": "حذف الرسالة",
	Download: "تنزيل",
	"Download message": "تنزيل الرسالة",
	"Raw message": "الرسالة الأصلية",
	"Message source including headers, body and attachments": "مصدر الرسالة بما في ذلك الترويسات والمحتوى والمرفقات",
	"HTML screenshot": "لقطة HTML",
	"Text body": "محتوى نصي",
	"Inline image": "صورة مضمّنة",
	"Inline images": "صور مضمّنة",
	"View previous message": "عرض الرسالة السابقة",
	"View next message": "عرض الرسالة التالية",
	"Return to SMS": "العودة إلى الرسائل النصية",
	"Return to Webhooks": "العودة إلى إشعارات الويب",
	"Message not found": "الرسالة غير موجودة",
	"Webhook not found": "إشعار الويب غير موجود",
	"Unread requests": "طلبات غير مقروءة",
	"Source IP": "عنوان IP المصدر",
	"Query Parameters": "معاملات الاستعلام",
	Replay: "إعادة إرسال",
	"https://your-service/webhook": "https://your-service/webhook",
	"Reload to see newer messages": "أعد التحميل لعرض الرسائل الأحدث",
	Subject: "الموضوع",
	Date: "التاريخ",
	"Return-Path": "مسار الإرجاع",
	"[ Unknown ]": "[ غير معروف ]",
	Unsubscribe: "إلغاء الاشتراك",
	"Show unsubscribe information": "إظهار معلومات إلغاء الاشتراك",
	"Hide unsubscribe information": "إخفاء معلومات إلغاء الاشتراك",
	"Add tags...": "إضافة وسوم...",
	"Type a tag...": "اكتب وسمًا...",
	"Invalid tag name": "اسم وسم غير صالح",
	"The SMTP or send API username the client authenticated with":
		"اسم مستخدم SMTP أو واجهة الإرسال الذي صادق به العميل",
	"Attachments in this message": "مرفقات هذه الرسالة",
	"Inline images in this message": "الصور المضمّنة في هذه الرسالة",
	"Attachment ({count})": "مرفق ({count})",
	"Attachments ({count})": "مرفقات ({count})",
	"Inline image ({count})": "صورة مضمّنة ({count})",
	"Inline images ({count})": "صور مضمّنة ({count})",
	HTML: "HTML",
	"HTML Source": "مصدر HTML",
	"Toggle Dropdown": "تبديل القائمة",
	Text: "نص",
	Raw: "أصلي",
	"HTML Check": "فحص HTML",
	"Link Check": "فحص الروابط",
	"Switch to {view} view": "التبديل إلى عرض {view}",
	"Error sending data to the server. Please refresh the page.":
		"حدث خطأ أثناء إرسال البيانات إلى الخادم. يُرجى تحديث الصفحة.",
	"Sign-in methods": "طرق تسجيل الدخول",
	"Link SSO providers to this local account, or add a local password if you signed in with SSO only. Linking requires a recent sign-in.":
		"اربط مزوّدي SSO بهذا الحساب المحلي، أو أضف كلمة مرور محلية إذا دخلت عبر SSO فقط. يتطلب الربط تسجيل دخول حديثًا.",
	"Unable to load linked sign-in methods.": "تعذّر تحميل طرق تسجيل الدخول المرتبطة.",
	"SSO identity unlinked.": "تم إلغاء ربط هوية SSO.",
	"Unable to unlink SSO identity.": "تعذّر إلغاء ربط هوية SSO.",
	"Local password saved.": "تم حفظ كلمة المرور المحلية.",
	"Unable to set local password (use at least 12 characters).":
		"تعذّر تعيين كلمة المرور المحلية (استخدم 12 حرفًا على الأقل).",
	"No SSO identities linked yet.": "لا توجد هويات SSO مرتبطة بعد.",
	Unlink: "إلغاء الربط",
	Link: "ربط",
	Linked: "مرتبط",
	"Set local password": "تعيين كلمة مرور محلية",
	"Save password": "حفظ كلمة المرور",
	Filters: "عوامل التصفية",
	"Email filters": "مرشحات البريد الإلكتروني",
	"Filter and narrow the email list.": "صفِّ قائمة البريد الإلكتروني وضيّق نتائجها.",
	"Sort emails": "ترتيب الرسائل",
	"Newest first": "الأحدث أولًا",
	"Oldest first": "الأقدم أولًا",
	"Largest first": "الأكبر أولًا",
	"Smallest first": "الأصغر أولًا",
	People: "الأشخاص",
	"Any address": "أي عنوان",
	Content: "المحتوى",
	"Contains words": "يحتوي على كلمات",
	"Exclude words": "استبعاد كلمات",
	"Date & time": "التاريخ والوقت",
	"Quick date ranges": "نطاقات تاريخ سريعة",
	"Last 15 minutes": "آخر 15 دقيقة",
	"Last hour": "آخر ساعة",
	"Last 6 hours": "آخر 6 ساعات",
	"Last 24 hours": "آخر 24 ساعة",
	"Last 7 days": "آخر 7 أيام",
	"Last 30 days": "آخر 30 يومًا",
	Today: "اليوم",
	Yesterday: "أمس",
	"On date": "في تاريخ",
	"From date and time": "من تاريخ ووقت",
	"To date and time": "إلى تاريخ ووقت",
	"Times use {timezone}.": "تُستخدم المنطقة الزمنية {timezone}.",
	"Time of day from": "وقت اليوم من",
	"Time of day until": "وقت اليوم حتى",
	"Time of day": "وقت اليوم",
	"Any hour": "أي ساعة",
	"Days of week": "أيام الأسبوع",
	Days: "الأيام",
	Mon: "الاثنين",
	Tue: "الثلاثاء",
	Wed: "الأربعاء",
	Thu: "الخميس",
	Fri: "الجمعة",
	Sat: "السبت",
	Sun: "الأحد",
	Weekdays: "أيام العمل",
	Weekends: "عطلة نهاية الأسبوع",
	"Read status": "حالة القراءة",
	Any: "أي",
	Read: "مقروء",
	"Has attachment": "يحتوي على مرفق",
	Tagged: "موسوم",
	Tag: "الوسم",
	"Any tag": "أي وسم",
	Size: "الحجم",
	"Larger than": "أكبر من",
	"Smaller than": "أصغر من",
	"{label} unit": "وحدة {label}",
	"Clear all": "مسح الكل",
	"Apply filters": "تطبيق المرشحات",
	"Sun\u2013Thu": "الأحد\u2013الخميس",
	"Fri\u2013Sat": "الجمعة\u2013السبت",
	"Selected environment": "البيئة المحددة",
	"SMS filters": "مرشحات الرسائل النصية",
	"Filter and narrow the SMS list.": "صفِّ قائمة الرسائل النصية وضيّق نتائجها.",
	"Sort SMS": "ترتيب الرسائل النصية",
	"Webhook filters": "مرشحات إشعارات الويب",
	"Filter and narrow the webhook list.": "صفِّ قائمة إشعارات الويب وضيّق نتائجها.",
	"Sort webhooks": "ترتيب إشعارات الويب",
	"Longest first": "الأطول أولًا",
	"Shortest first": "الأقصر أولًا",
	"Search — from:, to:, body:, is:inbound": "بحث — from:، to:، body:، is:inbound",
	"Search — method:, path:, header:, body:": "بحث — method:، path:، header:، body:",
	"Message text": "نص الرسالة",
	Direction: "الاتجاه",
	Outgoing: "صادرة",
	Incoming: "واردة",
	"Has media": "تحتوي على وسائط",
	Scheduled: "مجدولة",
	Length: "الطول",
	"Longer than": "أطول من",
	"Shorter than": "أقصر من",
	characters: "حرف",
	Body: "المحتوى",
	"Body contains": "المحتوى يتضمن",
	"Header name or value": "اسم الترويسة أو قيمتها",
	Host: "المضيف",
	Path: "المسار",
	"Active filters": "المرشحات النشطة",
	"Remove filter: {label}": "إزالة المرشح: {label}",
	Excludes: "يستبعد",
	Contains: "يحتوي على",
	After: "بعد",
	Before: "قبل",
	"Newer than": "أحدث من",
	"Older than": "أقدم من",
	Filter: "مرشح",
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
