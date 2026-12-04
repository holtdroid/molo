# Свой лаунчер и вынос системного UI (звонки, шторка, media) в клиенты

Статус: исследование; по требованию 9 мейнтейнера (2026-12-04) решения приняты — §3a, [plan.md](plan.md) решение 21; лаунчер сделан по варианту D (§2, решение 26), остальное не решено. Пометки: **[V]** проверено по коду или официальным докам, **[U]** по памяти или выводу, нужен спайк. ew — инженер-недели, как в `plan.md` §10.

## TL;DR

- **Гость «как Molo»** (тема, свой home, скрытые бары, своя шторка в клиентах) — **~7–9 ew**, риск низкий, поддержка почти нулевая: только публичные API и оверлеи. Место — P3 (гость) и P5/P6 (клиенты).
- **Форк Launcher3 не делаем**: 6–10 ew на старте плюс 1–2 ew на каждый релиз Android, сборка только в дереве AOSP.
- **Звонки** технически возможны, но это самая дорогая и рискованная часть: **~10–15 ew поверх WebRTC (P7)**. Упираются в захват звука собеседника, задержку, BYO GApps (без FCM VoIP-приложения не звонят в фоне) и ревью App Store (CallKit + PushKit, 4.2.7, Китай).
- **Требование 9 (решено 2026-12-04, §3a):** берём только дешёвое — без heads-up и шторки, без keyguard со своим оверлеем, без диалогов «приложение остановлено» (событие в Molo), оверлей «Agent is working» в клиенте вместо «лаунчера для агентов». ≈ 2.5 ew.
- **Прочий системный UI** (media → Now Playing, будильники, тосты, индикаторы мик/камеры, быстрые настройки) — **~4–6 ew**, дёшево и полезно. Нативные диалоги разрешений и свой share sheet не делаем.

## 1. С чего начинаем

Из holtdroid уже есть обкатанная механика [V]:
- статические RRO в образе `holtdroid-redroid` (#126): обои `default_wallpaper`, пустой `search_container_workspace` у Launcher3;
- fabricated overlays в рантайме из агента (`internal/agent/redroid/redroid.go`): экран блокировки, режим навигации, эмуляция выреза;
- правка workspace Launcher3 через sqlite (`launcher_<grid>.db`, #213) — хрупкая, в Molo от неё уже отказались («device mode, home не трогаем», `plan.md` §3).

`design/STYLE.md` требует не рисовать системные status bar и nav bar внутри кадра — дизайн уже исходит из того, что баров в стриме нет.

## 2. Лаунчер

### Варианты

| Вариант | Что | ew | Вердикт |
|---|---|---|---|
| **A. Форк Launcher3/QuickStep** | Recents и жесты живут в QuickStep (`TouchInteractionService`, SystemUISharedLib, WM Shell, скрытые API). Собирается только в дереве AOSP той же версии (~300+ ГБ, часы CI). Внешний вид Milk & Ink требует патчить вьюхи. Сетка (`InvariantDeviceProfile`) при live-resize переключает grid DB и теряет раскладку [U] | 6–10 + 1–2 на релиз | Нет |
| A'. RRO-темизация стокового Launcher3 | Цвета, форма иконок, шрифт, скрытый поиск | 1–2 | Только как стоп-гап |
| **B. Molo Home в molo-bridge** | Свой HOME на Compose в priv-app | MVP 2–3, паритет 5–7 | Да, MVP в P3 |
| **C. Нативный home в клиентах** | Сетка приложений рисуется в iOS/Android/web из `GET /v1/devices/{id}/apps`, тап → `launch` | 2–3 (часть уже в §5.8) | Да, в P5/P6 |
| **D. Заглушка + home в панели** | На устройстве — HOME-приложение без кода, только знак Molo; home screen рисует панель поверх стрима, пока заглушка на переднем плане | 1 | **Сделано** (2026-12-04), см. ниже |

### D. Molo Home: заглушка и home в панели (сделано)

Выбор мейнтейнера 2026-12-04 из макетов «Molo Home ideas» (артефакт, идея A «Полка»): на устройстве не свой лаунчер, а заглушка, весь home screen — в панели. Так получается то же, что B и C вместе, за малую цену: нет Kotlin-кода и сборки в дереве AOSP, нет AppWidgetHost и drawer (их и не нужно — требования «все приложения на home, без drawer, без виджетов»), а раскладка живёт на сервере и сразу общая для web и будущих клиентов.

- **Заглушка** — `android/molo-home` (пакет `molo.home`, активность `android.app.Activity` с `CATEGORY_HOME`, тема рисует знак Molo на фоне Milk или Ink, `values-night` для тёмной темы). Код — один `BroadcastReceiver` `molo.home.Apps` под `android.permission.DUMP` (его держит shell, сторонние приложения — нет): без extras отвечает строками `пакет\tназвание` всех launcher-активностей, с `--es package <пакет>` — `название\tPNG в base64` (иконка 192 px, как её рисует система: адаптивная, с маской устройства). Сервер зовёт его через `am broadcast -n molo.home/.Apps` и читает `data="…"`; `content query` для этого не годится — в образе redroid 15 он ничего не печатает. `scripts/molo-home.sh` собирает её `aapt2`, `javac` и `d8` и подписывает v1-подписью на одноразовом ключе (openssl); результат `internal/home/molo-home.apk` (~7 KiB) лежит в git и встраивается в бинарник. Пересобирать — только при изменении ресурсов, подняв `versionCode` в манифесте и `home.VersionCode`.
- **Установка.** Сервер ставит заглушку сам на каждом Run (`devices.Options.Prepare` → `home.Ensure`, в цикле reconcile раз в ~30 с, до трёх попыток на Run): нет пакета или старая версия — установка через ADB-туннель агента (как загрузка приложений), подписан другим ключом — удалить и поставить заново; затем `cmd role add-role-holder --user 0 android.app.role.HOME molo.home 0` и запуск HOME-интента (`am start -a android.intent.action.MAIN -c android.intent.category.HOME`), если держатель роли сменился: `KEYCODE_HOME` при выключенном экране теряется. Роль хранится в `/data` устройства, поэтому со второго Run это одна команда-проверка. Выключается `devices.moloHome: false`. Образы holtdroid не меняются (решение 12, [plan.md](plan.md) решение 26).
- **Состояние.** `GET /api/v1/devices/{id}/home/state` — `am stack list`: пакет на переднем плане, `home` (корневая задача типа `home`, `molo.home` или `com.android.launcher3`) и задачи приложений (`standard`, без лаунчеров) сверху вниз. Панель опрашивает его раз в 2 с, пока экран подключён, и сразу после кнопок «назад», «домой», «недавние».
- **Home screen в панели.** Пока `home` — поверх стрима слой идеи A: поиск, строка «Running» (переключиться или закрыть задачу — `am stack remove`, как смахнуть в recents), группы New → секции владельца → «Everything else» A–Z; долгое нажатие — меню «Move to…», «Remove». Слой не прячется: он уходит только вместе с home, когда на переднем плане другое приложение. Открытие — `monkey -p <пакет> -c LAUNCHER 1`: запускает или выводит задачу вперёд и убирает приложение из New.
- **Раскладка** — на сервере, одна на устройство (`home_layouts`, миграция `00022`): именованные секции пакетов по порядку, каждый пакет в одной секции, `newApps: new | az` (новые наверху до первого открытия или сразу по алфавиту), `version` для оптимистичной блокировки (устаревшая — 409). Приложения без секции всё равно на home. Приложения, которые были на устройстве при первом показе home, новыми не считаются. Список приложений и названия на языке устройства — от ресивера заглушки; иконки — тоже от неё, через общий кэш иконок (`app_icons`, иконка и название). Если заглушка не отвечает (`devices.moloHome: false`, старая сборка), список — `cmd package query-activities`, иконки — из сборки (holtdroid `apk.Parse`), названия — из кэша, таблицы системных AOSP (`com.android.deskclock` → Clock) или последней части пакета. Редактор — вкладка «Home screen» на странице устройства.
- **Recents.** Своего экрана recents у заглушки нет. На redroid 15 «недавние» при стороннем HOME открывают fallback `com.android.quickstep.RecentsActivity` из Launcher3QuickStep (он остаётся `config_recentsComponentName`), спайк 4 (§7) закрыт. Панель считает его home (пакет Launcher3) и показывает поверх свой слой со строкой «Running» — переключение и закрытие задач идут через неё.

### B. Molo Home (гость)

Платформа даёт всё публичными API [U]:
- `CATEGORY_HOME` + роль `android.app.role.HOME` по умолчанию (`default-permissions` в образе или `cmd role add-role-holder` при первой загрузке);
- `LauncherApps`: активности, профили, shortcuts (доступны только default-лаунчеру, то есть нам);
- `AppWidgetHost` + `bindAppWidgetIdIfAllowed` — `BIND_APPWIDGET` signature|privileged, priv-app биндит без диалога;
- `ACTION_CONFIRM_PIN_SHORTCUT/APPWIDGET`, обои через `windowShowWallpaper`;
- точки уведомлений — из уже запланированного NotificationListener того же bridge.

Recents: Launcher3QuickStep остаётся в образе как `config_recentsComponentName`. Сторонний HOME получает fallback recents — так работают все сторонние лаунчеры с Android 11 [U]. Что теряем: морф «приложение → иконка» при жесте домой (будет fade), часть анимаций predictive back. На удалённом стриме почти незаметно, а если nav bar выключен (§3), жестов нет вовсе: back/home/recents приходят кнопками клиента (`KEYCODE_BACK/HOME/APP_SWITCH` в scrcpy уже есть).

Плюсы: нативный Milk & Ink (Onest, токены STYLE.md), адаптивная сетка без grid DB с reflow при `wm size`/повороте/планшете, общий Kotlin/Compose-код с Android-клиентом, лаунчер сам отдаёт агенту список приложений, иконки и раскладку.

| Объём | ew |
|---|---|
| MVP: сетка, поиск, обои, long-press (info, удалить), бейджи | 2–3 |
| папки, drag & drop, страницы, док | +2 |
| виджеты с ресайзом, pin-запросы | +1.5–2 |

### C. Нативный home в клиентах

- Кнопка Home в клиенте открывает нативный экран (SwiftUI / Compose / web): сетка из `apps`, бейджи из inbox, запуск через `POST …/launch` (будит on-demand устройство).
- Bridge сообщает агенту «HOME на переднем плане», клиент показывает нативную сетку вместо стрима; устройство можно увести в eco.
- Плюсы: мгновенно, работает при спящем устройстве, тот же источник данных, что у шорткатов, App Intents и Glance-виджетов; меньше «Android» в кадре на iOS.
- Минусы: гостевые виджеты нативно не нарисовать (RemoteViews не рендерятся на iOS, на Android-клиенте нет ресурсов чужого пакета) — только зеркальные виджеты из P8 (4–6 ew).
- **Ревью iOS:** нативная сетка «чужих приложений» похожа на 4.2.7(e) «thin client for cloud apps» (`research/store-policy.md`). В iOS подавать как «Shortcuts / Recent» внутри экрана устройства: стрим главный, сетка вспомогательная. Не называть «launcher» или «app store».

| Объём | ew |
|---|---|
| сервер: `apps`, `launch`, событие HOME | 0.5–1 |
| iOS | 1–1.5 |
| Android (модель в KMP) | 0.5–1 |
| web | 0.5 |

### Свои recents

Не делать в госте. Если понадобятся — нативно в клиенте через `getRecentTasks` и снапшоты задач (privileged `REAL_GET_TASKS`/`MANAGE_ACTIVITY_TASKS`), +1–1.5 ew. По спросу.

## 3. SystemUI: тема и скрытие

### Тема (~1 ew, статические оверлеи в `16-lite`)
- **Monet seed** `#3B4FD8` через `settings put secure theme_customization_overlay_packages` (`system_palette`, `accent_color`, `color_source=preset`, `theme_style=TONAL_SPOT`) [U: ключи на 16 проверить]. Monet строит тональную палитру, точный цвет не гарантирован. Статический RRO на `system_accent1_*` конфликтует с fabricated overlay от `ThemeOverlayController` [U].
- **Шрифт** Onest в `/product/fonts` + `fonts_customization.xml` + RRO `config_headlineFontFamily`/`config_bodyFontFamily` [U]. Меняет системный UI и приложения на системном шрифте.
- **Форма иконок** — RRO `config_icon_mask` [U].
- **Обои** — RRO `default_wallpaper` цвета ground `#F6F4EF` [V, механика #126].
- Mainline-модули (PermissionController, IntentResolver, DocumentsUI) тему берут, но их layout оверлеями не переопределить. Settings и диалоги разрешений всё равно выглядят как Android — это уже в `lanes.md` как unavoidable.

### Скрытие баров, своя шторка и QS (1.5–2 ew, со спайком)
**Сделано (2026-12-04, проверено на redroid 15 на VPS):** каждое устройство Molo грузится с `androidboot.holtdroid_bars=minimal` (`provider.BarsArg`), настройки у пользователя нет. holtdroid-redroid (`73812b8`) по этому аргументу ставит `qemu.hw.mainkeys=1` из init до старта фреймворка, и нижней панели нет; статический RRO с `requiredSystemPropertyName=ro.boot.holtdroid_bars` сужает строку состояния до 8 dp; после загрузки `cmd statusbar send-disable-flag clock system-icons notification-icons statusbar-expansion` убирает с неё часы, значки и уведомления и запрещает шторку, в том числе свайпом. В рантайме это не сделать: `cmd overlay fabricate` не принимает dimen, а пользовательский оверлей `config_showNavigationBar` и `qemu.hw.mainkeys`, выставленный после загрузки, не применяются без перезапуска фреймворка.
- **Nav bar:** RRO `config_showNavigationBar=false` на `android` (или `qemu.hw.mainkeys=1`, читается ли на 16 — [U]). Навигация с клиента, совпадает с планом iOS «кнопка назад» (§5.6).
- **Status bar**, по надёжности:
  1. `cmd statusbar send-disable-flag clock system-icons notification-icons statusbar-expansion` или `StatusBarManager.disable` из bridge (`STATUS_BAR` signature|privileged): бар пустой и не раскрывается, inset остаётся; стрим обрезается сверху (`crop=` у scrcpy-server), клиент рисует свою строку статуса.
  2. RRO `status_bar_height=0` — проще для стрима, но может сломать раскладку SystemUI, cutout, insets. Только после спайка.
- **Шторка и heads-up:** `statusbar-expansion` выключен, `settings put global heads_up_notifications_enabled 0`. Шторку рисует клиент — это уже запланированный inbox и режим «Только в шторке Molo» (§5.7).
- **Быстрые настройки в клиенте:** тёмная тема (`cmd uimode night`), DND (`cmd notification set_dnd`), громкость (аппаратные кнопки клиента → `AudioManager`), поворот, питание (eco/sleep).
- **Своя строка статуса в клиенте:** соединение, eco, индикаторы мик/камеры гостя (`AudioRecordingCallback`, `CameraManager.AvailabilityCallback`) — требование STYLE.md о видимом индикаторе.
- SystemUI целиком не убрать: system_server от него зависит, только приглушить.

## 3a. Требование 9: что берём (решено 2026-12-04)

Мейнтейнер предложил, как опцию: прятать системные уведомления и показывать их как свои с историей, заменить экран блокировки оверлеем на стриме, завести «лаунчер для агентов», пока пользователь видит наш оверлей, и так же скрыть системные диалоги. Оценка — [agent-platform.md](agent-platform.md) §13.

| Идея | Решение | ew | Фаза |
|---|---|---|---|
| Системные уведомления не показывать, показывать свои с историей | Да: `statusbar-expansion` и `heads_up_notifications_enabled 0` из §3 становятся решением; история — шторка устройства в клиенте поверх inbox | 0.5 | P3 (гость), дизайн истории — P4 |
| Экран блокировки | Да: `locksettings set-disabled true`; «заблокировано/спит» рисует клиент поверх стрима; опционально PIN Molo | 0.5 | P3 |
| «Лаунчер для агентов» под нашим оверлеем | Подмену лаунчера **не делаем**: оверлей «Agent is working» в клиенте (размытый стрим, лента шагов, «Перехватить») решает ту же задачу. Molo Home из §2 остаётся отдельным пунктом | 1 | P2d (web), P5/P6 |
| «Приложение остановлено», ANR | Да: `hide_error_dialogs` / `show_first_crash_dialog` [U, спайк на 16]; падение из logcat → уведомление Molo, событие агенту, `needs_repair` у скрипта | 0.5 + спайк | P3 |
| Диалоги разрешений, share sheet | Нет (mainline, §5); политика автогранта | — | — |

Хрупкого (форк SystemUI, подмена лаунчера, перехват окон) в этом наборе нет.

## 4. Звонки

### Главные оговорки
- В образе нет телефонии и RIL: сотовых звонков нет, только VoIP-приложения внутри устройства.
- Без BYO GApps большинство VoIP-приложений не получают FCM и не звонят в свёрнутом виде. Ценность фичи завязана на GApps.

### Как bridge видит звонки и управляет ими

| Механизм | Что даёт | Требования | Роль |
|---|---|---|---|
| **A. NotificationListener** (уже в bridge) | `Notification.CallStyle` / `category=call`: имя, аватар, приложение; answer/decline/hang up через `PendingIntent.send()` | Публичный API; на 14+ для запуска Activity из фона может понадобиться `START_ACTIVITIES_FROM_BACKGROUND` (priv-app) [U] | Основной путь |
| **B. Non-UI InCallService** + `METADATA_INCLUDE_SELF_MANAGED_CALLS` | Объекты `Call` self-managed звонков, `answer/reject/disconnect/hold` | Meta-data есть с API 26 [V]; бинд non-UI сервиса — `CONTROL_INCALL_EXPERIENCE` (signature\|privileged) [U]; нужен Telecom в lite-образе (`android.software.telecom`) [U] | Надёжное управление там, где приложение интегрировано с Telecom. Спайк 0.5–1 |
| **C. Аудио-сигнал** | `MODE_IN_COMMUNICATION`, `AudioPlaybackCallback` с `USAGE_VOICE_COMMUNICATION` | Публичный API | Универсальный индикатор «идёт звонок», переключает клиент в дуплекс |
| D. Accessibility | Нажатие кнопок экрана звонка | Хрупко | Только fallback |

### Аудио — главный технический риск
- **Uplink** (мик клиента → приложение): `Mic.java` уже регистрирует AudioPolicy loop-back mix, включая capture preset 7 = VOICE_COMMUNICATION [V по коду; на реальном звонке не проверено].
- **Downlink** (голос собеседника → клиент):
  - scrcpy `output` = REMOTE_SUBMIX [V]; voice-comm в `MODE_IN_COMMUNICATION` идёт по phone-стратегии на primary-выход и, скорее всего, в submix не попадает [U, высокая вероятность];
  - scrcpy `playback` (AudioPlaybackCapture) `USAGE_VOICE_COMMUNICATION` не захватывает по определению API [V];
  - `voice-call*` источники рассчитаны на модем [U].
- **Решения:**
  1. Свой AudioPolicy mix на рендер по `USAGE_VOICE_COMMUNICATION` с `voiceCommunicationCaptureAllowed` (`CAPTURE_VOICE_COMMUNICATION_OUTPUT`), процесс root как `Mic.java`. Спайк 1 ew, риск — `ALLOW_CAPTURE_BY_NONE` у отдельных приложений.
  2. Свой primary audio HAL (AIDL, 16): PCM выхода и входа через сокет к агенту, как аудио Cuttlefish. Захватывает всё, заменяет REMOTE_SUBMIX и `Mic.java`. 2–3 ew на C++. Самый надёжный путь.
- **Эхо:** в госте акустической связи нет, AEC обязан делать клиент (iOS voiceProcessing, Android `VOICE_COMMUNICATION` + AEC, web `echoCancellation`). В Chrome AEC надёжен для удалённых WebRTC-треков, для WebAudio — нет [U].
- **Задержка:** собеседник ↔ VoIP-сервер ↔ гость ↔ VPS ↔ клиент, два jitter-буфера. Ожидаемо 250–400 мс mouth-to-ear [U] при ориентире <150 мс. **На текущем scrcpy-аудио поверх WS/TCP звонки не делать — нужен WebRTC (P7).**

### Клиенты

**iOS (CallKit + PushKit), 2.5–3.5 ew.**
- Каждый VoIP-push обязан закончиться `reportNewIncomingCall`, иначе iOS убивает приложение и перестаёт будить [V]. PushKit без CallKit нельзя [V].
- Relay: `apns-push-type: voip`, topic `<bundle>.voip` (~0.5 ew). Шифротекст сохраняется: сразу репорт нейтрального «Incoming call», затем расшифровка и `CXCallUpdate`; если звонок уже снят — репорт и сразу `reportCall(endedAt:)`.
- Аудиосессия под CallKit (`didActivate`), WebRTC в ручном режиме `RTCAudioSession` [U].
- **Риски ревью (сильнее технических):**
  - нативный CallKit-интерфейс для звонков конкретных приложений внутри удалённого устройства уводит от «generic mirror» к 4.2.7(e) «thin client for cloud apps» — угроза листингу [U, интерпретация];
  - конфликт с позиционированием developer tool и подтверждение «серого» сценария (фермы, мультиаккаунты);
  - ревьюеру нужен демо-сервер с тестовым VoIP;
  - Китай: CallKit-приложения в 2018 снимали по требованию MIIT [V, отчёты 2018] — исключить CN storefront или выключить CallKit для CN;
  - в копи не писать «Android», формулировка — «входящий звонок на вашем удалённом устройстве».
- **Рекомендация:** первые версии без CallKit. Входящий звонок — alert-push `interruption-level: time-sensitive` с действиями Open/Decline, ответ внутри приложения на экране устройства. CallKit — отдельный релиз с review notes.

**Android-клиент, 1.5–2 ew.** Core-Telecom `CallsManager.addCall` (self-managed) + `CallStyle` + full-screen intent + FCM high-priority. `USE_FULL_SCREEN_INTENT` с 22.01.2025 Play по умолчанию даёт только звонилкам и будильникам [V]; нужна декларация в Play Console, отнесут ли «удалённое тестовое устройство» к calling — риск [U]. Fallback — запрос через `ACTION_MANAGE_APP_USE_FULL_SCREEN_INTENT` или heads-up.

**Web, 0.5–1 ew.** Открытая вкладка — свой sheet звонка с рингтоном. Закрытая — Web Push с `requireInteraction`, без рингтона. На iOS Web Push только для PWA на домашнем экране [U].

**Экран звонка в Milk & Ink** (аватар, имя, таймер, mute, speaker, hang up; видео — это стрим): ~1 ew на общую модель и вёрстку.

### Сумма по звонкам
- Этап 1 (до WebRTC): детекция A + C, событие `call` в SSE агента, time-sensitive push и in-app sheet ответа/отклонения — **~2–3 ew**.
- Полный дуплекс: аудио (mix или HAL) 2–3, InCallService 1, iOS CallKit 2.5–3.5, Android Core-Telecom + FSI 1.5–2, web 0.5–1, экран 1 — **~10–13 ew поверх WebRTC**, +1–2 без него (AEC, латентность), что не рекомендуется.

## 5. Прочий системный UI

| Что | Гость | Клиенты | ew | Вердикт |
|---|---|---|---|---|
| Шторка уведомлений | NotificationListener → inbox | уже в плане (§5.7, P4) | — | — |
| Media controls | `MediaSessionManager.getActiveSessions(listener)` [U]: метаданные, обложка, `TransportControls` | iOS `MPNowPlayingInfoCenter`/`MPRemoteCommandCenter` (законно: Molo сам играет звук стрима); Android media3 MediaSession; web `navigator.mediaSession` | 1.5–2 | Да, высокая ценность |
| Будильники | `AlarmManager.getNextAlarmClock()` + `ACTION_NEXT_ALARM_CLOCK_CHANGED` | заранее ставить локальный будильник клиента: iOS 26 AlarmKit [U, ревью], Android `setAlarmClock`; иначе time-sensitive push | 1–1.5 | Да |
| Тосты | с API 30 рисует SystemUI; ловятся AccessibilityService (`TYPE_NOTIFICATION_STATE_CHANGED`) [U] | нативный snackbar поверх стрима | 0.5 | Да |
| Индикаторы мик/камеры, статус | callbacks аудио и камеры, сеть/VPN от агента | строка статуса клиента | 0.5–1 | Да (входит в §3) |
| Громкость, DND | `AudioManager`, `NotificationManager` | аппаратные кнопки и QS клиента | 0.5 | Да |
| Live Updates (16: `ProgressStyle`) | через NotificationListener | iOS Live Activities через ActivityKit push из relay, Android ProgressStyle | 2–3 | По спросу |
| Диалоги разрешений | `GrantPermissionsActivity` в mainline, заменить нельзя | нативный sheet через accessibility | 1.5–2 | Нет: хрупко, лучше политика авто-гранта |
| Share sheet | IntentResolver (mainline), RRO `config_chooserActivity` [U] | нативный share с файлами гостя | 2–3 | Нет; share target «Send to my phone» в bridge за 0.5 закрывает главное |
| Биометрия | свой fingerprint/face HAL | прокси Face ID / BiometricPrompt | ≥3 | P8-класс |

## 6. Сводка и место в фазах

| Блок | ew | Фаза |
|---|---|---|
| Тема гостя (Monet seed, шрифт, иконки, обои) | ~1 | P3 |
| Скрытие баров, своя строка статуса, шторка и QS в клиентах | 1.5–2 | P3 (гость), P5/P6 (клиенты) |
| Molo Home MVP в bridge | 2–3 | P3 |
| Нативный home в клиентах (как Shortcuts/Recent) | 2–3 | P5/P6 |
| **Гость «как Molo»** | **~7–9** | |
| Media, будильники, тосты, громкость | 3.5–4.5 | P3 (bridge) + P5/P6 |
| Звонки, этап 1 (детекция + push + in-app sheet) | 2–3 | P3 + P4/P5/P6 |
| Звонки, полный дуплекс | 10–13 | после P7 (WebRTC) и BYO GApps |
| iOS CallKit | входит выше | отдельное решение после оценки 4.2.7, без CN |
| Molo Home: папки, страницы, виджеты | 3.5–4 | по спросу |
| Требование 9: heads-up, keyguard, диалоги ошибок (§3a) | 1.5 | P3 |
| Оверлей «Agent is working» в клиенте (§3a) | 1 | P2d (web), P5/P6 |
| Форк Launcher3 | 6–10 + 1–2/релиз | нет |

## 7. Спайки (в P0/P3)

1. ~~`config_showNavigationBar=false` и disable flags SystemUI~~ — сделано на 15 (§3, `holtdroid_bars`); на 16 проверить при переходе.
2. Crop стрима против insets при пустом status bar.
3. Monet seed без обоев, ключи `theme_customization_overlay_packages` на 16.
4. ~~Fallback recents при стороннем HOME~~ — проверено на 15 с заглушкой (§2 D).
5. Telecom в lite-образе: `pm has-feature android.software.telecom`, `dumpsys telecom`, тестовый self-managed звонок, non-UI InCallService.
6. Захват downlink `USAGE_VOICE_COMMUNICATION`: AudioPolicy mix на рендер против своего audio HAL.
7. `locksettings set-disabled true` и скрытие диалогов ошибок (`hide_error_dialogs`, `show_first_crash_dialog`) на redroid 16 (§3a).

## 8. Ключевые риски

1. Downlink звонка может оказаться незахватываемым без своего аудио-HAL.
2. App Store: CallKit для звонков приложений удалённого устройства → 4.2.7(e) и конфликт с позиционированием developer tool; нативная сетка приложений — тот же риск в меньшей степени.
3. Play: декларация `USE_FULL_SCREEN_INTENT` для не-calling приложения.
4. Задержка звонка без WebRTC и близкого VPS.
5. Без GApps/FCM VoIP-приложения в госте не звонят в фоне — фича бесполезна большинству без BYO GApps.

## Источники

- [TelecomManager — METADATA_INCLUDE_SELF_MANAGED_CALLS](https://developer.android.com/reference/android/telecom/TelecomManager#METADATA_INCLUDE_SELF_MANAGED_CALLS)
- [InCallService](https://developer.android.com/reference/android/telecom/InCallService)
- [AudioPlaybackCaptureConfiguration](https://developer.android.com/reference/android/media/AudioPlaybackCaptureConfiguration)
- [scrcpy doc/audio.md](https://github.com/Genymobile/scrcpy/blob/master/doc/audio.md)
- [Self-managed calling / Core-Telecom](https://developer.android.com/develop/connectivity/telecom/selfManaged)
- [AOSP: third-party call apps](https://source.android.com/docs/core/connect/third-party-call-apps)
- [Play: FGS and full-screen intent requirements](https://support.google.com/googleplay/android-developer/answer/13392821)
- [AOSP FSI limits](https://source.android.com/docs/core/permissions/fsi-limits)
- [Responding to VoIP notifications from PushKit](https://developer.apple.com/documentation/pushkit/responding-to-voip-notifications-from-pushkit)
- [TechCrunch 2018: CallKit apps pulled from China](https://techcrunch.com/2018/05/25/googles-duo-and-ciscos-webex-teams-among-the-voip-apps-pulled-from-the-china-app-store)

Локально: `docs/plan.md` (§5.6–5.8, §10, §11), `docs/research/store-policy.md`, `docs/research/lanes.md` (§9), `design/STYLE.md`; в holtdroid — `design/decisions.md` (#126, #213), `internal/agent/redroid/redroid.go`, `images/session/Mic.java`.
