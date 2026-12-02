# API

База: `/api`. JSON, поля в `camelCase`, время — **миллисекунды Unix**, деньги — целые рубли.
Авторизация — пара httpOnly-cookie (подробности и схема в [AUTH.md](AUTH.md)): `session` — access-токен
(JWT, 15 минут, `Path=/`) и `refresh_token` — refresh-токен (7 суток бездействия, не дольше 30 суток с входа,
`Path=/api/auth`). Для не-браузерных клиентов поддержан заголовок `Authorization: Bearer <access-токен>`.
Идентификатор пользователя **никогда** не передаётся в запросах — сервер берёт его из сессии.

Ошибки: `{ "error": "текст для пользователя", "code": "machine_code" }` + HTTP-статус
(400 валидация, 401 не вошли, 403 нет прав (`forbidden`), аккаунт заблокирован (`account_blocked`) или чужой Origin (`bad_origin`), 404, 409 конфликт состояния, 429 лимит входа, 413/415 загрузка).

## Таймеры
Не считайте оставшееся время по `Date.now()` клиента: запросите `GET /api/time` → `{ "now": ms }`,
запомните разницу с `Date.now()` и вносите её в расчёт. Статус лота сервер уже отдаёт с учётом `endsAt`.
Обратный отсчёт считается на клиенте до `endsAt`; `endsAt` может **вырасти** (антиснайп, см. ниже), поэтому
всегда берите актуальное значение из последнего ответа или WebSocket-события. Серверное время приходит и в
каждом WebSocket-сообщении (`now`), так что поправку можно уточнять без отдельных запросов.

## Справочники
| Метод | Путь | Ответ |
|---|---|---|
| GET | `/api/categories` | `[{ id, name, description, subs: [{ id, name }] }]` |
| GET | `/api/dorms` | `[{ id, name }]` |
| GET | `/api/time` | `{ now }` |

## Авторизация
| Метод | Путь | Тело | Ответ |
|---|---|---|---|
| POST | `/auth/register` | `{ name, username, dormId, password, confirm }` | 201 `User` + cookie |
| POST | `/auth/login` | `{ username, password }` | `User` + cookie (10 попыток / 5 мин с одного IP) |
| POST | `/auth/refresh` | — (нужна cookie `refresh_token`) | `{ status, accessExpiresAt }` + новые cookie (ротация) |
| POST | `/auth/logout` | — | `{ status }`; завершает текущую сессию, стирает cookie; идемпотентен |
| POST | `/auth/logout-all` | — | `{ status }`; завершает все сессии пользователя |
| GET | `/auth/me` | — | `User` или 401 |

Ошибки `/auth/refresh`: `401 invalid_refresh` (нет/неизвестный/просроченный/отозванный токен),
`401 refresh_reused` (предъявлен уже использованный токен — вся сессия отозвана), `409 refresh_conflict`
(другая вкладка только что обновила тот же токен; cookie не менялись — повторите исходный запрос, а при новом 401 —
`/auth/refresh` ещё раз). При 401 cookie стираются. Другие запросы с чужого `Origin` → `403 bad_origin`.

Правила: никнейм 3–32 (буквы/цифры/`_.-`, без учёта регистра уникален);
пароль 6–72 байта; `dormId` — из `/dorms`. Telegram не запрашивается и не хранится.

`User = { id, username, name, dormId, createdAt, role, frozen }` — отдаётся только владельцу.
`role`: `user` или `admin` (администраторов назначает только команда `make admin-create`, см. «Админ-панель»).
Администратор, созданный командой, может не иметь общежития (`dormId: 0`).

**Блокировка.** Заблокированный пользователь не может войти (`403 account_blocked`, пароль при этом проверяется
первым — неверный пароль по-прежнему даёт 401), а уже выданные ему токены перестают работать сразу:
любой запрос с сессией возвращает `403 account_blocked` и стирает cookie, ставки по WebSocket отклоняются.
Текст ошибки `account_blocked` содержит причину, указанную администратором, второй строкой:
`Ваш аккаунт заблокирован администратором.\nПричина: <текст>` (без второй строки, если причина не указана).
Причина отдаётся только тому, кто доказал владение аккаунтом (верный пароль или действующая сессия), —
по неверному паролю она не раскрывается (401). Клиент показывает этот текст на странице входа.
Чужие профили не публичны: имя автора лота — `authorUsername`, имена в ставках — `username`.

## Профиль (нужна сессия)
| Метод | Путь | Тело / ответ |
|---|---|---|
| PUT | `/me/profile` | `{ name, dormId }` → `User` |
| PUT | `/me/username` | `{ newUsername }` → `User` |
| PUT | `/me/password` | `{ current, newPassword, confirm }` → `{ status }`; текущий пароль проверяется |
| GET | `/me/stats` | `{ created, participated, won, sold, rating, complaints }` (`rating = won + sold`, жалоб пока нет → 0) |
| GET | `/me/lots` | `[Lot]` — мои лоты (все статусы) |
| GET | `/me/bids` | `[Lot]` — лоты, где я ставил; `myMaxBid` — моя максимальная ставка |

## Лоты
`Lot = { id, title, description, image, thumb, images?, category, subcategory, authorId, authorUsername, dormId,
startPrice, step, currentPrice, minBid, bidsCount, leaderId|null, myMaxBid, createdAt, endsAt, status, contact?,
durationSec, antiSnipeWindowSec, antiSnipeExtendSec, startsAt|null, hidden?, moderationReason? }`

* `image` — главное фото (полный размер), `thumb` — его миниатюра для каталога и списков. `images` —
  `[{ id, url, thumb }]` все фото по порядку (первое главное, до 5); приходит только в ответах по одному лоту
  (`GET /lots/{id}`, `POST /lots`, `PUT /lots/{id}/images`, админские `GET`/`PUT /admin/lots/{id}`), в списках его нет.
  У лотов, созданных до появления нескольких фото, одно фото; миниатюры у него нет, `thumb` равен `image`.

* `status`: `pending | approved | rejected | active | finished | cancelled` (`active` уже с учётом `endsAt`).
  Жизненный цикл: новый лот → `pending` (ждёт администратора; только у новичков и при подозрительной активности,
  см. «Модерацию при создании») или сразу `active` → `finished`; `pending` → `approved` (одобрен, ждёт назначенного
  начала) или сразу `active`; `rejected` — отклонён; `cancelled` — отменён автором или администратором.
  Публично (каталог, `GET /lots/{id}`, ставки) видны только `active`, `finished` и `cancelled`, не снятые с публикации.
  Лот в статусах `pending`, `approved`, `rejected` или снятый с публикации (`hidden`) видят только автор, администратор и
  пользователи, уже делавшие на него ставки; для остальных — `404`. «Мои лоты» (`/me/lots`) показывают все статусы.
* `step`, `durationSec`, `antiSnipeWindowSec`, `antiSnipeExtendSec` — параметры аукциона, которые автор задал при создании
  (см. «Создание лота» и «Антиснайп»). Окно и продление равны 0, если продление выключено.
* `durationSec` — заявленная длительность аукциона; `startsAt` — когда аукцион начался (или начнётся, если лот `approved`).
  Пока лот не `active`, `endsAt` лишь расчётный. Таймер на странице показывайте только для `active`.
* `moderationReason` — причина отказа, снятия или отмены; видна автору лота (и администратору).
* `currentPrice` — лидирующая ставка или `startPrice`; `minBid` — `startPrice`, пока ставок нет (первая ставка может равняться стартовой цене), далее `currentPrice + step`.
* `dormId` — общежитие продавца. `myMaxBid` = 0 для анонима или если ставок нет.
* `contact = { role, name, userId, dialogId? }` — **только** продавцу и победителю завершённого лота со ставками
  (`role`: «Победитель» / «Продавец» — роль собеседника). Остальным поля нет. Контакты теперь внутри платформы:
  `dialogId` — диалог с собеседником (создаётся автоматически при завершении аукциона); у лотов, завершённых до появления
  чата, его нет — откройте диалог через `POST /chat/dialogs { userId }`.

| Метод | Путь | Описание |
|---|---|---|
| GET | `/lots` | Каталог (только опубликованные лоты). Query: `category`, `sub`, `q`, `status` (`active` по умолчанию, `finished`, `all`), `sort`, `priceMin`, `priceMax`, `dormId`, `page`. → `{ lots, page, totalPages, total }`, 20 на страницу |
| GET | `/lots/{id}` | Один лот |
| POST | `/lots` | Создать лот (сессия) → 201 `Lot`: `pending` (заявка на модерацию; аукцион начнётся после одобрения администратором) или сразу `active`, если модерация не требуется |
| DELETE | `/lots/{id}` | Отменить: только автор, только активный и **без ставок** → `Lot` |
| GET | `/lots/{id}/similar` | До 4 активных лотов той же категории |
| GET | `/lots/random` | `{ id }` случайного активного (`category`, `sub` опционально), `{ id: null }` если нет |

`sort`: `ending` (по умолчанию: активные по близости окончания), `new`, `price_asc`, `price_desc`,
`title_asc`, `title_desc`, `bids`. Поиск `q` — по названию и описанию без учёта регистра.

### Создание лота — два шага
1. `POST /api/uploads` (multipart, поле `file`) — по одному запросу на каждое фото → `201 { url: "/uploads/<имя>.jpg", thumb: "/uploads/<имя>_t.jpg" }`.
   Проверяется всё сразу: размер до 5 МБ, тип по содержимому (JPEG/PNG/GIF/WebP), расширение имени и заявленный
   `Content-Type` не должны противоречить содержимому (415 `bad_type`), не больше 36 мегапикселей (413), файл должен
   открываться как картинка (422 `bad_image`). Сервер перекодирует картинку: основное фото до 1600 px по длинной
   стороне и миниатюра до 640 px, оба JPEG; поворот по EXIF применяется, метаданные (в том числе геолокация)
   удаляются, прозрачность заливается белым, у GIF берётся первый кадр. Не больше 40 загрузок за 10 минут на
   пользователя (429 `rate_limited`). Файлы лежат на диске (`UPLOAD_DIR`, в docker — том `uploads_data`), в БД только пути.
2. `POST /api/lots` `{ title, description, images: [<url из шага 1>, …], category, subcategory, startPrice, step?, durationSec?, antiSnipeWindowSec?, antiSnipeExtendSec? }` —
   от 1 до 5 фото, первое главное. Старое поле `image` (одно фото) принимается как `images` из одного элемента.
   Один и тот же файл нельзя использовать в двух лотах (409 `image_in_use`).

Лимиты: название ≤300, описание ≤5000, стартовая цена 1…100 000 000, подкатегория должна принадлежать категории.
Локальные `blob:`-ссылки не принимаются.

**Параметры аукциона** задаёт автор лота; все четыре необязательны (не переданное или `null` — значение по умолчанию):

| Поле | Значение | По умолчанию |
|---|---|---|
| `step` | минимальный шаг ставки, ₽: 1…100 000 000 | 1 |
| `durationSec` | длительность, секунды: от 60 (1 минута) до 2 592 000 (30 суток) | 86 400 (1 сутки) |
| `antiSnipeWindowSec` | окно антиснайпа, секунды: 1…86 400; **не больше `durationSec`** | 120 (но не больше `durationSec`) |
| `antiSnipeExtendSec` | на сколько продлевается аукцион, секунды: 1…86 400 | 120 |

Нули в обоих полях антиснайпа выключают продление; ноль только в одном — если второе не передано — тоже выключает его,
а если передано положительное — ошибка. Числа должны быть целыми (дробное значение — `400 bad_json`).
Нарушение любого правила — `400 validation` с понятным текстом. Правила проверяются в трёх местах: на фронтенде, на бэкенде
(`model/auction.go`) и ограничениями CHECK в БД (миграция 008). Прежнее поле `hours` больше не используется
(оно игнорируется, и применяется длительность по умолчанию), общие границы из `/admin/settings` убраны.

### Модерация при создании
Лот уходит на модерацию (`pending`) только в двух случаях; параметры задаёт администратор (`moderationMinAuctions`, `moderationLotsPerHour`
в `/admin/settings`):
* **новичок** — автор провёл меньше `moderationMinAuctions` аукционов (считаются завершённые лоты автора, не снятые с публикации);
* **подозрительная активность** — новый лот у автора `moderationLotsPerHour`-й или дальше за последний час (считая новый;
  учитываются все созданные лоты, в том числе отклонённые и удалённые).

Значение 0 выключает соответствующий признак; если выключены оба, модерации нет. Лимит в час 1 отправляет на проверку каждый лот.
Лоты администраторов не модерируются. Остальные лоты получают статус `active` сразу при создании (`startsAt` = момент создания,
`endsAt` = старт + длительность). Решение пишется в журнал: `lot.created` (`moderation`: `new_user`, `burst`, `admin`, `trusted`), а при
публикации без модерации ещё `lot.approved` (`auto: true`, без исполнителя) и `auction.started`.
Клиенту достаточно смотреть на `status` в ответе `POST /lots`.

### Фото лота: изменение автором
`PUT /api/lots/{id}/images` `{ images: [url, …] }` → `200 Lot`. Автор задаёт полный набор фото: порядок списка
становится порядком галереи, первое — главное. Так делается всё: добавить (новый url из `POST /api/uploads`),
удалить (убрать из списка), переставить, выбрать главное (поставить первым). Если список совпал с текущим, ничего
не меняется. От 1 до 5 фото. Файлы убранных фото удаляются с диска (с небольшой задержкой, если их не использует другой лот).

| Статус лота | Что происходит |
|---|---|
| `pending` | фото меняются, лот остаётся на модерации |
| `rejected` | фото меняются, лот возвращается в `pending`, причина отказа и решение модератора сбрасываются |
| `approved` | фото меняются, лот возвращается в `pending`, запланированный старт (`startsAt`) сбрасывается: администратор одобряет заново |
| `active`, `finished`, `cancelled` | нельзя: 409 `locked` |

Проверка на сервере, под блокировкой лота, поэтому аукцион не успеет начаться между проверкой и записью.
Менять фото может только автор: чужой лот, который ещё не опубликован, отвечает 404, чужой опубликованный — 403.
В журнал пишется событие `lot.images_changed` (`{ title, total, added, removed, previousStatus, status? }`).

## Ставки
| Метод | Путь | Описание |
|---|---|---|
| GET | `/lots/{id}/bids` | `[{ id, lotId, userId, username, amount, createdAt }]`, новые первыми |
| POST | `/lots/{id}/bids` | `{ amount }` → 201 `{ bid, lot, extended }` (лот уже обновлён; `extended: true` — сработал антиснайп) |

Правила проверяет сервер (транзакция с блокировкой лота): аккаунт не заблокирован (403 `account_blocked`),
не свой лот (403 `own_lot`), лот опубликован (иначе 404), аукцион не закрыт (409 `lot_closed`), не лидер (409 `already_leading`), `amount ≥ minBid` (400 `bid_too_low`).
Клиентские проверки оставьте только для удобства — доверять им нельзя.

### Антиснайп
Защита от ставок «на последней секунде» настраивается у каждого лота отдельно (`antiSnipeWindowSec`, `antiSnipeExtendSec`).
Ставка, принятая меньше чем за «окно» до конца аукциона, **сдвигает конец на «продление»**: `endsAt += antiSnipeExtendSec`.
Срок только растёт; продлений может быть сколько угодно. Окно не может быть длиннее длительности аукциона. Нулевые значения
выключают защиту. Параметры не меняются после начала аукциона и не зависят от переменных окружения или настроек
администратора. Время сверяется по часам БД внутри транзакции ставки, поэтому ставка не может «проскочить» после конца
аукциона. Об уже случившемся продлении клиент узнаёт из `extended` в ответе на ставку и в событии `bid`.

## WebSocket (реалтайм)
`GET /api/ws` → апгрейд до WebSocket (RFC 6455), текстовые JSON-сообщения. Access-токен берётся из cookie `session`
при подключении: без неё можно следить за лотами, но не ставить. Браузер откроет сокет сам:
`new WebSocket((location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/api/ws')`.
Запросы с чужого `Origin` отклоняются (403); дополнительные источники — переменная `WS_ALLOWED_ORIGINS`.
Лимиты: сообщение ≤ 16 КБ, ≤ 50 подписок на соединение, ≤ 100 сообщений за 10 с (иначе `rate_limited`,
при многократном превышении соединение закрывается кодом 1008). Пользователь определяется один раз, при
рукопожатии (по access-cookie); дальше соединение не перепроверяется. Заблокированный пользователь подключается как
аноним, а при блокировке его открытые сокеты закрываются (кодом 1008). Сервер шлёт ping каждые 25 с (браузер отвечает
сам); молчащее соединение закрывается через 60 с. Реалтайм работает в одном экземпляре бэкенда.

**Клиент → сервер**
| Сообщение | Ответ |
|---|---|
| `{ "type": "subscribe", "lotId": 12, "reqId": "1" }` | `snapshot` (текущее состояние), затем события по лоту |
| `{ "type": "unsubscribe", "lotId": 12 }` | `unsubscribed` |
| `{ "type": "bid", "lotId": 12, "amount": 1500, "reqId": "2" }` | `bid_ok` или `error` (правила и коды те же, что у REST) |
| `{ "type": "ping" }` | `pong` с серверным временем |
| `{ "type": "chat_send", "dialogId": 5, "body": "Привет", "reqId": "3" }` | `chat_sent` или `error` (нужна сессия; см. «Внутренний чат») |
| `{ "type": "chat_read", "dialogId": 5, "upTo": 120, "reqId": "4" }` | `chat_read_ok` или `error`; `upTo` — id последнего прочитанного сообщения (0 или без поля — весь диалог) |

`reqId` — необязательная метка до 64 символов, возвращается в ответе. Ставить можно и через REST — оба пути
равноценны, события рассылаются в любом случае.

**Сервер → клиент** (`now` — серверное время, мс Unix)
| `type` | Поля | Когда |
|---|---|---|
| `hello` | `now, userId\|null` | сразу после подключения |
| `snapshot` | `lotId, lot, now, reqId?` | ответ на `subscribe` |
| `bid` | `lotId, bid, lot, extended, now` | новая ставка на лот (всем подписчикам, включая ставившего) |
| `bid_ok` | `lotId, bid, lot?, extended, now, reqId?` | подтверждение ставки, сделанной через WS (приходит после `bid`) |
| `lot_finished` | `lotId, lot, now` | аукцион закончился по таймеру сервера |
| `lot_cancelled` | `lotId, lot, now` | автор отменил лот |
| `unsubscribed`, `pong` | `lotId` / `now` | ответы |
| `chat_sent` | `dialogId, message, now, reqId?` | ответ на `chat_send`: сообщение записано |
| `chat_message` | `dialogId, message, dialog?, unread?, now` | новое сообщение в диалоге: от собеседника, системное или моё с другой вкладки. `dialog` — диалог глазами получателя (чтобы показать новый диалог в списке), `unread` — всего непрочитанных |
| `chat_read_ok` | `dialogId, readId, dialogUnread, unread, reqId?` | ответ на `chat_read` |
| `chat_read` | `dialogId, readId, dialogUnread, unread` | я прочитал диалог в другой вкладке |
| `chat_peer_read` | `dialogId, userId, readId` | собеседник прочитал диалог до сообщения `readId` |
| `chat_dialog` | `dialog` | диалог изменился (блокировка собеседника) |
| `error` | `code, message, reqId?, lotId?, dialogId?` | отказ; коды REST (`bid_too_low`, `lot_closed`, …) и служебные: `bad_json`, `bad_request`, `validation`, `unauthorized`, `unknown_type`, `not_found`, `too_many_subscriptions`, `rate_limited`, `internal`; для чата — см. «Внутренний чат» |

`lot` в событиях — публичное состояние `{ id, status, currentPrice, minBid, bidsCount, leaderId, endsAt }`,
одинаковое для всех. Полей, зависящих от зрителя (`myMaxBid`, `contact`), там нет: получив `lot_finished`,
перезапросите `GET /api/lots/{id}` (там появится `contact` — собеседник и его диалог).

Гарантии: события одного лота приходят в порядке фиксации в БД, `snapshot` не может обогнать или потерять
событие. Статусы `finished` и `cancelled` терминальны (единственное исключение — администратор может аннулировать итог
завершённого аукциона при разборе спора: тогда подписчики получат `lot_cancelled`). Администратор может также
принудительно завершить (`lot_finished`) или отменить (`lot_cancelled`) идущий аукцион. Подписаться на лот,
не прошедший модерацию, нельзя (`not_found`). При обрыве соединения переподключитесь и снова
отправьте `subscribe` — снимок восстановит актуальное состояние (пропущенные события заново не присылаются).

## Внутренний чат (нужна сессия)
Вместо Telegram: личные диалоги внутри платформы. Один диалог на пару пользователей. Сообщения доставляются
по WebSocket (см. выше), история, «прочитано» и счётчики хранятся в БД; всё, что делается по сокету, доступно и через REST.

```
Dialog  = { id, peer: { id, username, name }, lastMessage: Message|null, unread, myReadId, peerReadId,
            blockedByMe, blockedMe, createdAt, updatedAt }
Message = { id, dialogId, senderId|null, kind: "text"|"system", body, lotId?, createdAt }
```
`senderId = null` и `kind = "system"` — системное сообщение (итог аукциона). «Прочитано»: моё сообщение прочитано
собеседником, если его `id ≤ peerReadId`. `unread` — чужие (и системные) сообщения с `id > myReadId`.

| Метод | Путь | Тело / ответ |
|---|---|---|
| GET | `/chat/dialogs` | `{ dialogs: [Dialog], unread }` — диалоги с сообщениями, свежие сверху (до 100); `unread` — всего непрочитанных |
| GET | `/chat/unread` | `{ unread }` — для счётчика на плавающей кнопке |
| GET | `/chat/users?q=` | `{ users: [{ id, username, name, dialogId? }] }` — поиск по имени и никнейму **среди жильцов своего общежития** (до 20; без себя и заблокированных; пустой `q` — первые по алфавиту; `dialogId` — диалог уже есть) |
| POST | `/chat/dialogs` | `{ userId }` → `Dialog` — открыть диалог (при необходимости создать пустой; в списке он появится после первого сообщения) |
| GET | `/chat/dialogs/{id}` | `Dialog` |
| GET | `/chat/dialogs/{id}/messages?before=&limit=` | `{ messages: [Message], hasMore, myReadId, peerReadId }` — от старых к новым; `before` — id сообщения, выше которого не брать (подгрузка вверх); `limit` по умолчанию 50, максимум 100 |
| POST | `/chat/dialogs/{id}/messages` | `{ body }` → 201 `Message` (то же, что `chat_send`) |
| POST | `/chat/dialogs/{id}/read` | `{ upTo? }` → `{ dialogId, readId, dialogUnread, unread }` |
| POST | `/chat/dialogs/{id}/block` | → `Dialog` с `blockedByMe: true` — заблокировать собеседника |
| DELETE | `/chat/dialogs/{id}/block` | → `Dialog` — разблокировать |
| POST | `/chat/dialogs/{id}/report` | `{ reason }` (1–500 символов) → 201 `{ id, status: "open", attached }` — пожаловаться на диалог; к жалобе прикрепляются последние 30 сообщений (копией на момент подачи). Повторная нерассмотренная жалоба от того же человека — `409 already_reported`, пустой диалог — `409 empty_dialog`; не больше 10 жалоб в час |

**После аукциона** (по таймеру или принудительном завершении администратором), если у лота есть победитель, сервер
в той же транзакции создаёт диалог «продавец ↔ победитель» (если у пары он уже есть — использует его) и кладёт в него
системное сообщение с названием лота, победителем и итоговой ценой (`kind: "system"`, `senderId: null`, `lotId`).
Обоим участникам приходит `chat_message`; блокировки и заморозка на системное сообщение не влияют. Без ставок диалог не создаётся.

Диалог можно начать с жильцом своего общежития (`403 other_dorm` — с чужим) или с тем, с кем был завершённый
аукцион (продавец ↔ победитель). Чужой или несуществующий диалог — `404 not_found`.

**Лимиты и запреты** (проверяет сервер; коды одинаковы для REST и `error` в WebSocket):
* текст сообщения 1–1000 символов, пробелы по краям и управляющие символы убираются (`400 validation`);
* не больше 15 сообщений за 30 секунд с пользователя (`429 rate_limited`); поиск — 60 запросов в минуту, новые диалоги — 30 в час;
* заблокированный не пишет (`403 account_blocked`), замороженный — тоже (`403 account_frozen`, и новых диалогов не начинает; читать может);
* заблокировать собеседника можно в любой момент: пока блокировка включена, писать в диалог нельзя ни ему (`403 blocked_by_peer`),
  ни самому блокирующему (`403 you_blocked_peer`); системные сообщения при этом приходят;
* писать забаненному нельзя (`403 recipient_unavailable`).

Событие `chat_message` приходит обоим участникам на все их открытые вкладки, кроме вкладки-отправителя (она получает
`chat_sent`); сообщения одного диалога приходят в порядке записи в БД.

## Админ-панель (`/api/admin/*`, только роль `admin`)

Без сессии — `401`, с ролью `user` — `403 forbidden`. Роль проверяется по БД при каждом запросе, поэтому снятие
роли и блокировка действуют сразу. Изменяющие запросы пишутся в журнал событий. Списки постраничные:
`?page=1&pageSize=20` (до 100) → `{ <ключ>, total, page, pageSize, totalPages }`. Периоды: `from`, `to` —
миллисекунды Unix или дата `ГГГГ-ММ-ДД` (UTC; `to` с датой включает весь день). Везде, где нужна причина
(`reason`), она обязательна, кроме блокировки и принудительного завершения, и не длиннее 1000 символов.

### Администраторы: создание и откат
Не через API, а командой в терминале (в Docker — внутри контейнера `backend`):

| Команда | Что делает |
|---|---|
| `make admin-create` | Спрашивает `username` и пароль (повтор пароля — в интерактивном режиме). Нет такого пользователя — дополнительно спрашивает имя (необязательно, Enter — пропустить) и создаёт пользователя с ролью `admin`; есть — меняет роль на `admin`, остальные данные не трогает. Хеш пароля (bcrypt) сохраняется в PostgreSQL в обоих случаях; у существующего пользователя сессии отзываются, блокировка снимается |
| `make admin-delete` | Откат (спрашивает `username` и подтверждение). Аккаунт, который создала `admin-create` и у которого нет лотов, ставок и переписки, удаляется; иначе снимается только роль `admin` |

Вход — на общей странице входа по `username`. Правила `username` те же, что при регистрации.
Для запуска без Docker:
`make admin-create-local`.

### Пользователи
| Метод | Путь | Описание |
|---|---|---|
| GET | `/admin/users` | Список и поиск. Query: `q` (ID, имя или username), `role`, `blocked` (`true`/`false`) → `{ users: [AdminUser], … }` |
| GET | `/admin/users/{id}` | `{ user: AdminUser, stats: UserStats }` — подробная информация |
| GET | `/admin/users/{id}/activity` | История активности (события, где пользователь — субъект или исполнитель). Query: `type`, `from`, `to` → `{ events, … }` |
| GET | `/admin/users/{id}/lots` | Все лоты пользователя любых статусов (`status` — фильтр) → `{ lots, … }` |
| GET | `/admin/users/{id}/bids` | История ставок → `{ bids: [{ id, lotId, lotTitle, lotStatus, amount, createdAt, leading }], … }` |
| POST | `/admin/users/{id}/block` | `{ reason? }` → `AdminUser`; отзывает все сессии. Администратора и себя заблокировать нельзя (409) |
| POST | `/admin/users/{id}/unblock` | → `AdminUser` |
| POST | `/admin/users/{id}/freeze` | `{ reason? }` → `AdminUser`; заморозка: вход и ставки работают, но писать в чат и начинать диалоги нельзя (`403 account_frozen`). Администратора и себя заморозить нельзя (409) |
| POST | `/admin/users/{id}/unfreeze` | → `AdminUser` |

`AdminUser = { id, username, name, dormId, createdAt, role, frozen, blocked, blockedAt, blockedReason?, blockedBy?,
frozenAt, frozenReason?, frozenBy?, lotsCount, bidsCount, lastActivity }`.

### Жалобы на чат
Администратор читает чужую переписку **только при наличии жалобы**: других путей к диалогам пользователей нет. Каждое чтение
записывается в журнал событий (тип `chat.admin_read`: кто из администраторов, чьи жалоба и диалог, сколько сообщений) в той же
транзакции, что и выборка: нет записи в журнале — нет и данных. Список и карточка жалобы (без текста переписки) не журналируются.

| Метод | Путь | Описание |
|---|---|---|
| GET | `/admin/chat/reports` | Query: `status` (`open`/`resolved`/`dismissed`), `userId` (жалобы на этого пользователя) → `{ reports: [ChatReport], … }`, нерассмотренные сверху |
| GET | `/admin/chat/reports/{id}` | `{ report: ChatReport }` — без текста переписки |
| GET | `/admin/chat/reports/{id}/evidence` | `{ report, messages: [Message], hasMore: false }` — сообщения, прикреплённые к жалобе (копии на момент подачи), от старых к новым. Доступно для любой жалобы. **Пишется в журнал** |
| GET | `/admin/chat/reports/{id}/messages?before=&limit=` | `{ report, messages, hasMore }` — вся переписка диалога **до момента подачи жалобы** (позже написанное недоступно), страницами от новых к старым (`before` — id сообщения). Только для нерассмотренной жалобы (иначе `409 report_closed`). **Каждая страница пишется в журнал** |
| POST | `/admin/chat/reports/{id}/resolve` | `{ status: "resolved"\|"dismissed", resolution? }` → `{ report }`; `resolved` — нарушение подтверждено, `dismissed` — отклонена. Повторно — `409 already_resolved`. Меры к пользователю — отдельно: `/admin/users/{id}/freeze`, `/block` |

`ChatReport = { id, dialogId, status, reason, reporter: { id, username, name }, reported: { id, username, name },
attached, createdAt, resolvedAt, resolvedBy?, resolution? }`. Чтение переписки не меняет «прочитано» у участников. В журнале (`/admin/events`)
появляются типы `chat.report_created`, `chat.report_resolved`, `chat.admin_read`, а также `user.frozen` и `user.unfrozen`.

### Модерация лотов
| Метод | Путь | Описание |
|---|---|---|
| GET | `/admin/lots` | Все лоты. Query: `status` (`pending`, `approved`, `rejected`, `active`, `finished`, `cancelled`, `all`), `q`, `category`, `sub`, `authorId`, `sort` (для `pending` по умолчанию `old` — давно ждущие первыми) → `{ lots, … }` |
| GET | `/admin/lots/{id}` | `{ lot, author }`; `lot` с `moderationReason`, `moderatedBy`, `moderatedAt` |
| POST | `/admin/lots/{id}/approve` | `{ startsAt? }` — только `pending`. Без `startsAt` (или в прошлом) аукцион начинается сразу (`active`), иначе лот становится `approved` и стартует сам в назначенное время (до года вперёд). Срок отсчитывается от фактического старта |
| POST | `/admin/lots/{id}/reject` | `{ reason }` — только `pending` → `rejected` |
| PUT | `/admin/lots/{id}` | Редактирование: любые из `title`, `description`, `image` (заменяет главное фото; url из `POST /api/uploads`, остальные фото не трогает), `category`+`subcategory` (только вместе), `startPrice`, `step`, `durationSec`, `antiSnipeWindowSec`, `antiSnipeExtendSec` → `{ lot, changed }`. Цена, шаг, длительность и продление — только пока аукцион не начался (иначе 409 `locked`). Параметры проверяются по тем же правилам, что при создании, вместе с текущими значениями лота (например, нельзя сократить длительность короче окна продления) |
| POST | `/admin/lots/{id}/unpublish` | `{ reason }` — принудительное снятие с публикации: лот скрывается из публичного доступа (`hidden`); идущий или ожидающий старта аукцион отменяется (`cancelled`) |
| DELETE | `/admin/lots/{id}` | `{ reason }` — безвозвратное удаление вместе со ставками и файлами фото; история остаётся в журнале |
| GET | `/admin/lots/{id}/history` | История изменений лота (события без ставок; работает и для удалённого лота) → `{ events, … }` |

### Аукционы
| Метод | Путь | Описание |
|---|---|---|
| GET | `/admin/auctions` | `status`: `active` (по умолчанию), `finished`, `cancelled`, `all`; `q`, `category`, `sub`, `sort` → `{ auctions: [Lot], … }`. Лоты на модерации сюда не входят |
| GET | `/admin/auctions/{id}` | `AuctionDetail = { lot, bids, author, winner, finalPrice, closed }`; `author` и `winner` — `{ id, username, name }`; `winner`/`finalPrice` = `null`, пока ставок нет |
| GET | `/admin/auctions/{id}/bids` | История ставок → `{ bids, total }` |
| POST | `/admin/auctions/{id}/finish` | `{ reason? }` — принудительное завершение идущего аукциона; победитель — текущий лидер → `AuctionDetail` |
| POST | `/admin/auctions/{id}/cancel` | `{ reason }` — отмена идущего аукциона; ставки остаются в истории → `AuctionDetail` |
| POST | `/admin/auctions/{id}/resolve` | Разрешение спора по **завершённому** аукциону: `{ action, reason, bidId? }`. `dismiss` — результат остаётся; `remove_bid` — удалить спорную ставку (`bidId`), победитель и цена пересчитываются; `annul` — аннулировать результат (аукцион становится `cancelled`) → `AuctionDetail` |

### Журнал событий
`Event = { id, createdAt, type, label, userId, username?, actorId, actorUsername?, byAdmin, lotId, details }`.
`userId` — о ком событие, `actorId` — кто совершил (для действий администратора — он сам).

| Метод | Путь | Описание |
|---|---|---|
| GET | `/admin/events` | Журнал, новые первыми. Фильтры: `userId` (субъект или исполнитель), `lotId`, `type` (точный тип или группа с точкой: `lot.`), `byAdmin=true` (действия администраторов), `from`, `to` → `{ events, … }` |
| GET | `/admin/events/types` | `{ types: [{ type, label }], groups: [{ type, label }] }` для фильтра |

Типы: `user.registered`, `user.login`, `user.blocked`, `user.unblocked`, `lot.created`, `lot.updated`, `lot.images_changed`, `lot.approved`,
`lot.rejected`, `lot.unpublished`, `lot.deleted`, `lot.cancelled`, `bid.placed`, `bid.removed`, `auction.started`,
`auction.finished`, `auction.force_finished`, `auction.cancelled`, `auction.annulled`, `auction.dispute_resolved`,
`settings.updated`, `category.*`, `subcategory.*`, `dorm.*`, `admin.cli_*`. Завершение аукциона по сроку
записывается сервером (`auction.finished`, с победителем и ценой), в том числе если аукцион закончился, пока сервер был остановлен.

### Статистика
| Метод | Путь | Описание |
|---|---|---|
| GET | `/admin/stats` | Общая статистика за период (`from`, `to`; без них — за всё время) |
| GET | `/admin/stats/users/{id}` | Статистика пользователя за период |

`OverallStats = { usersTotal, usersRegistered, usersActive, usersBlocked, lotsCreated, lotsPending, auctionsActive,
auctionsFinished, auctionsCancelled, bidsTotal, avgBidsPerAuction, topCategories: [{ id, name, lots, bids }],
topUsers: [{ id, username, name, lots, bids, score }], activeWindowDefault, from, to }`.
`usersActive` — пользователи с собственными действиями в системе за период (если период не задан — за последние 30 суток,
`activeWindowDefault: true`). `avgBidsPerAuction` — ставок на один аукцион, начавшийся в период. Категории — по числу
ставок, затем лотов; активные пользователи — по сумме лотов и ставок. `lotsPending` и `usersBlocked` — текущие значения.
`UserStats = { userId, lotsCreated, bidsPlaced, participated, won, sold, spentTotal, earnedTotal, events, registeredAt, lastActivity, from, to }`.

### Системные настройки
| Метод | Путь | Описание |
|---|---|---|
| GET | `/admin/settings` | `{ settings, defaults }` |
| PUT | `/admin/settings` | Любые из полей `settings`; остальные не меняются → `{ settings, defaults }` |

`settings = { moderationMinAuctions, moderationLotsPerHour }` — правила модерации новых лотов (порог аукционов для новичков,
0…100 000, по умолчанию 3, и лотов за час, 0…1 000, по умолчанию 5; 0 — признак выключен). Настройки действуют на новые лоты.
Пока администратор ничего не менял, действуют значения по умолчанию. Параметры аукционов (шаг ставки, длительность, антиснайп)
администратор не настраивает: их задаёт автор лота.

### Справочники: категории, подкатегории, общежития
Заполняет администратор: в коде и в миграциях ничего не зашито, после установки справочники пусты (пока нет общежитий, регистрация невозможна; пока нет категорий — нельзя создать лот). Новые `id` строятся из названия (`Книги и учебники` →
`knigi-i-uchebniki`, при совпадении добавляется `-2`, `-3`…); можно передать свой `id` (латиница, цифры, дефис) — занятый даёт 409.

| Метод | Путь | Тело |
|---|---|---|
| POST | `/admin/categories` | `{ name, description?, id? }` → 201 `{ id, name, description, subs: [] }` |
| PUT | `/admin/categories/{id}` | `{ name, description? }` |
| DELETE | `/admin/categories/{id}` | Вместе с подкатегориями. `409 in_use`, если в категории есть лоты |
| POST | `/admin/categories/{id}/subcategories` | `{ name, id? }` → 201 `{ id, name }` (`id` подкатегории уникален во всём справочнике) |
| PUT | `/admin/categories/{id}/subcategories/{sub}` | `{ name }` |
| DELETE | `/admin/categories/{id}/subcategories/{sub}` | `409 in_use`, если есть лоты |
| POST | `/admin/dorms` | `{ name }` → 201 `{ id, name }` (номер выдаётся автоматически; название уникально без учёта регистра) |
| PUT | `/admin/dorms/{id}` | `{ name }` |
| DELETE | `/admin/dorms/{id}` | `409 in_use`, если в общежитии есть пользователи |

Публичные `GET /categories` и `GET /dorms` отдают актуальное содержимое.

## Что менять во фронтенде
`store.js` сейчас синхронный и содержит бизнес-логику. При интеграции: цены, лидера, число ставок, статус,
фильтры, сортировку и пагинацию брать с сервера (поля `Lot`), а не считать по моковым массивам;
`placeBid`/`cancelLot`/`register`/`login` превратить в вызовы `src/api.js` с показом `error`;
сессию определять через `GET /auth/me` при старте (не хранить `currentUserId` и токены в localStorage); при 401 один раз вызвать `POST /auth/refresh` и повторить запрос (см. AUTH.md);
в форме создания лота загружать файл через `uploadImage`, а не `URL.createObjectURL`.
### Внутренний чат вместо Telegram
* Убрать поле Telegram из регистрации, профиля и карточки пользователя (бэкенд его не принимает и не отдаёт; лишние поля в
  запросах игнорируются). Блок контактов на странице лота: вместо `contact.telegram` показывать `contact.name` и кнопку «Написать»
  (`contact.dialogId` → открыть диалог; нет `dialogId` — `POST /chat/dialogs { userId: contact.userId }`).
* Плавающая кнопка справа снизу: счётчик из `GET /chat/unread` при старте, дальше обновлять по событиям WebSocket
  (`chat_message.unread`, `chat_read.unread`). Окно: список диалогов (`GET /chat/dialogs`), поиск людей своего общежития
  (`GET /chat/users?q=`), переписка (`GET /chat/dialogs/{id}/messages`, подгрузка вверх через `before`).
* Один общий сокет `/api/ws` и для торгов, и для чата. Отправка — `chat_send` (ответ `chat_sent` с вашим `reqId`; событие
  `chat_message` отправителю не приходит, только его другим вкладкам). Открытый диалог — слать `chat_read` с `upTo` = id
  последнего показанного сообщения. «Прочитано» у своих сообщений: `message.id ≤ dialog.peerReadId`, обновляется событием `chat_peer_read`.
* Показывать ошибки по `code`: `rate_limited`, `account_frozen`, `account_blocked`, `you_blocked_peer`, `blocked_by_peer`,
  `recipient_unavailable`, `validation` (поле `message` готово к показу). При `blockedByMe`/`blockedMe` отключать поле ввода.
* Системные сообщения (`kind: "system"`, `senderId: null`) рисовать отдельно; `lotId` — ссылка на лот.
* Кнопка «Пожаловаться» в диалоге → `POST /chat/dialogs/{id}/report { reason }`; кнопка «Заблокировать» → `POST /chat/dialogs/{id}/block`.
* Админ-панель: раздел жалоб (`/admin/chat/reports`, чтение переписки пишется в журнал), кнопки «Заморозить / Разморозить» в карточке
  пользователя (`AdminUser.frozen`), новые типы событий журнала приходят с подписями из `/admin/events/types`.
