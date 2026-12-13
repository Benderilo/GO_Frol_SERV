PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    login         TEXT    NOT NULL UNIQUE,
    password_hash TEXT    NOT NULL,
    display_name  TEXT    NOT NULL DEFAULT '',
    role          TEXT    NOT NULL DEFAULT 'admin',
    created_at    TEXT    NOT NULL,
    updated_at    TEXT    NOT NULL
);

-- Контент сайта хранится одним JSON-документом: так приложение может
-- редактировать любую секцию целиком, без миграций под каждое поле.
CREATE TABLE IF NOT EXISTS site_content (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    payload    TEXT    NOT NULL,
    revision   INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT    NOT NULL
);

-- Реквизиты ИП: одна строка на всю базу. Лежат единым JSON по той же причине,
-- что и наполнение сайта: поля тут добавляются часто, а миграция на каждое —
-- лишняя работа. В печатные документы подставляются отсюда.
CREATE TABLE IF NOT EXISTS company (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    payload    TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS clients (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL,
    phone      TEXT    NOT NULL DEFAULT '',
    email      TEXT    NOT NULL DEFAULT '',
    address    TEXT    NOT NULL DEFAULT '',
    note       TEXT    NOT NULL DEFAULT '',
    tag        TEXT    NOT NULL DEFAULT '',
    -- Реквизиты контрагента для накладной, УПД и акта сверки. Пустые,
    -- если клиент — физлицо без них.
    inn          TEXT    NOT NULL DEFAULT '',
    kpp          TEXT    NOT NULL DEFAULT '',
    bank_name    TEXT    NOT NULL DEFAULT '',
    bank_account TEXT    NOT NULL DEFAULT '',
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    -- Доступ клиента в личный кабинет: код входа хранится хешем.
    portal_code_hash  TEXT    NOT NULL DEFAULT '',
    portal_enabled    INTEGER NOT NULL DEFAULT 0,
    portal_last_login TEXT    NOT NULL DEFAULT '',
    -- Точка на карте, присланная из MAX: по ней строится маршрут в навигаторе.
    -- 0, 0 — точки нет; адрес текстом живёт отдельно в address.
    lat        REAL    NOT NULL DEFAULT 0,
    lon        REAL    NOT NULL DEFAULT 0,
    -- Объект, к которому прикреплён клиент: у одного клиента бывает
    -- несколько адресов, и оплата/заказ привязаны к конкретному.
    object_id  INTEGER REFERENCES objects(id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS idx_clients_name ON clients(name);
CREATE INDEX IF NOT EXISTS idx_clients_object ON clients(object_id);

-- Деньги везде в копейках целым числом. Дробное REAL для сумм не годится:
-- 1999.99 в двоичной дроби не представимо точно, и сумма ста платежей
-- перестаёт совпадать с итогом — в сверке с клиентом это всплывает первым.
CREATE TABLE IF NOT EXISTS orders (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    client_id   INTEGER REFERENCES clients(id) ON DELETE SET NULL,
    title       TEXT    NOT NULL,
    description TEXT    NOT NULL DEFAULT '',
    status      TEXT    NOT NULL DEFAULT 'new',
    price_kop   INTEGER NOT NULL DEFAULT 0,
    due_date    TEXT    NOT NULL DEFAULT '',
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL,
    closed_at   TEXT    NOT NULL DEFAULT '',
    worker_id   INTEGER REFERENCES workers(id) ON DELETE SET NULL,
    -- Куда ехать по заказу. Пусто — едем по адресу из карточки клиента:
    -- у одного клиента бывает несколько объектов.
    address     TEXT    NOT NULL DEFAULT '',
    lat         REAL    NOT NULL DEFAULT 0,
    lon         REAL    NOT NULL DEFAULT 0,
    object_id   INTEGER REFERENCES objects(id) ON DELETE SET NULL,
    -- Номер и дата договора, на который опирается заказ.
    contract_no   TEXT NOT NULL DEFAULT '',
    contract_date TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_orders_status ON orders(status);
CREATE INDEX IF NOT EXISTS idx_orders_client ON orders(client_id);
CREATE INDEX IF NOT EXISTS idx_orders_closed ON orders(closed_at);
CREATE INDEX IF NOT EXISTS idx_orders_object ON orders(object_id);

-- Касса: одна книга на все деньги. Оплата по заказу — такой же приход,
-- как и любой другой, просто со ссылкой на заказ. Держать платежи отдельно
-- от расходов значило бы считать остаток по двум таблицам и однажды забыть
-- про одну из них.
--
-- Сумма всегда положительная, знак несёт direction: так отчёт по статьям
-- складывается без разбора знаков, а «расход −500» нельзя ввести случайно.
--
-- method — не только способ оплаты, но и счёт хранения: у наличных, карты
-- и расчётного счёта отдельные балансы (AccountBalances). Перевод между
-- счетами — две строки, связанные перекрёстно pair_id: сальдо каждого
-- счёта остаётся суммой своих строк, а удаление перевода убирает обе
-- половины сразу.
-- doc_id — документ-основание: оплата, проведённая по счёту.
CREATE TABLE IF NOT EXISTS cash_ops (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    direction   TEXT    NOT NULL DEFAULT 'in',   -- in | out
    amount_kop  INTEGER NOT NULL,
    method      TEXT    NOT NULL DEFAULT 'cash', -- cash | card | account
    category    TEXT    NOT NULL DEFAULT '',
    order_id    INTEGER REFERENCES orders(id) ON DELETE SET NULL,
    client_id   INTEGER REFERENCES clients(id) ON DELETE SET NULL,
    pair_id     INTEGER REFERENCES cash_ops(id) ON DELETE SET NULL,
    doc_id      INTEGER REFERENCES documents(id) ON DELETE SET NULL,
    note        TEXT    NOT NULL DEFAULT '',
    -- Когда деньги двинулись. Может отличаться от момента записи:
    -- расход часто вносят вечером, а был он утром.
    happened_at TEXT    NOT NULL,
    created_at  TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_cash_order ON cash_ops(order_id);
CREATE INDEX IF NOT EXISTS idx_cash_happened ON cash_ops(happened_at);
CREATE INDEX IF NOT EXISTS idx_cash_direction ON cash_ops(direction, happened_at);

-- Заявки с формы на сайте.
-- Справочник того, что продаётся и расходуется: услуги, работы, материалы.
-- Вид хранится полем, а не тремя таблицами с одинаковым набором колонок:
-- отличие материала только в том, что у него есть склад.
CREATE TABLE IF NOT EXISTS catalog_items (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT    NOT NULL DEFAULT 'service',
    name       TEXT    NOT NULL,
    unit       TEXT    NOT NULL DEFAULT 'шт.',
    price_kop  INTEGER NOT NULL DEFAULT 0,
    cost_kop   INTEGER NOT NULL DEFAULT 0,
    note       TEXT    NOT NULL DEFAULT '',
    archived   INTEGER NOT NULL DEFAULT 0,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_catalog_kind ON catalog_items(kind, name);

-- Движения материала: приход положительным количеством, списание отрицательным.
-- Остаток нигде не хранится, а считается как сумма движений: отдельное число
-- рано или поздно разошлось бы с историей, и найти, где именно, было бы нечем.
--
-- Количество — в тысячных долях единицы, целым числом, по той же причине,
-- по которой деньги в копейках: 0.1 в двоичной дроби не представима точно,
-- и остаток после сотни списаний перестал бы быть круглым.
CREATE TABLE IF NOT EXISTS stock_moves (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    item_id    INTEGER NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    order_id   INTEGER REFERENCES orders(id) ON DELETE SET NULL,
    qty_milli  INTEGER NOT NULL,
    cost_kop   INTEGER NOT NULL DEFAULT 0,
    note       TEXT    NOT NULL DEFAULT '',
    created_at TEXT    NOT NULL,
    cash_op_id INTEGER REFERENCES cash_ops(id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS idx_stock_item ON stock_moves(item_id, id);
CREATE INDEX IF NOT EXISTS idx_stock_order ON stock_moves(order_id);

-- Позиции заказа: из чего сложилась его цена. Итог заказа пересчитывается
-- сервером из этих строк, поэтому у заказа с составом orders.price_kop —
-- не отдельная правда, а сумма позиций.
--
-- Название и цена копируются в строку, а не берутся из справочника по ссылке:
-- позицию справочника потом переименуют или подорожает, а в выданном клиенту
-- документе должно остаться то, о чём договаривались.
CREATE TABLE IF NOT EXISTS order_items (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    order_id      INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    catalog_id    INTEGER REFERENCES catalog_items(id) ON DELETE SET NULL,
    kind          TEXT    NOT NULL DEFAULT 'service',
    name          TEXT    NOT NULL,
    unit          TEXT    NOT NULL DEFAULT 'шт.',
    qty_milli     INTEGER NOT NULL DEFAULT 1000,
    price_kop     INTEGER NOT NULL DEFAULT 0,
    cost_kop      INTEGER NOT NULL DEFAULT 0,
    -- Движение склада, которым строка списана. Пусто — материал ещё на складе.
    stock_move_id INTEGER REFERENCES stock_moves(id) ON DELETE SET NULL,
    sort          INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_order_items_order ON order_items(order_id, sort, id);

-- Документы: черновики, проведённые и аннулированные. Номер присваивается
-- при проведении и закрепляется навсегда: аннулированный номер не пере-
-- используется, иначе в учёте и у клиента окажутся разные документы
-- с одним номером.
--
-- snapshot — замороженное содержимое печатной формы (JSON): стороны, строки,
-- итоги, НДС. Проведённый документ печатается из снапшота, а не собирается
-- заново из живых данных заказа: правка заказа не должна менять то, что уже
-- выдано клиенту. У черновика в той же колонке лежит редактируемый черновик
-- содержимого.
--
-- order_id обнуляем: смета живёт до заказа, акт сверки — по клиенту за период.
CREATE TABLE IF NOT EXISTS documents (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    order_id    INTEGER REFERENCES orders(id) ON DELETE CASCADE,
    client_id   INTEGER REFERENCES clients(id) ON DELETE SET NULL,
    kind        TEXT    NOT NULL,
    status      TEXT    NOT NULL DEFAULT 'draft', -- draft | issued | annulled
    year        INTEGER NOT NULL DEFAULT 0,
    number      INTEGER,                          -- NULL у черновика
    title       TEXT    NOT NULL DEFAULT '',
    total_kop   INTEGER NOT NULL DEFAULT 0,
    doc_date    TEXT    NOT NULL DEFAULT '',      -- дата документа, YYYY-MM-DD
    period_from TEXT    NOT NULL DEFAULT '',      -- период сверки: начало
    period_to   TEXT    NOT NULL DEFAULT '',      -- период сверки: конец
    snapshot    TEXT    NOT NULL DEFAULT '',      -- содержимое печатной формы
    issued_at   TEXT    NOT NULL DEFAULT '',
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_number ON documents(kind, year, number);
-- Один действующий документ вида на заказ — наследие счёта и акта:
-- перевыпуск того же счёта не должен порождать новый номер.
CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_order_kind
    ON documents(order_id, kind) WHERE order_id IS NOT NULL AND status = 'issued';
CREATE INDEX IF NOT EXISTS idx_documents_client ON documents(client_id);
CREATE INDEX IF NOT EXISTS idx_documents_kind_date ON documents(kind, doc_date);

CREATE TABLE IF NOT EXISTS requests (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL,
    phone      TEXT    NOT NULL DEFAULT '',
    message    TEXT    NOT NULL DEFAULT '',
    source     TEXT    NOT NULL DEFAULT 'site',
    status     TEXT    NOT NULL DEFAULT 'new',
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    address    TEXT    NOT NULL DEFAULT '',
    -- Кто написал в MAX: по этому id бот сообщает клиенту о смене статуса.
    max_user_id INTEGER NOT NULL DEFAULT 0,
    -- Заказ, заведённый по заявке. Кнопка «Заказ» в приложении открывает
    -- его, а не создаёт второй.
    order_id   INTEGER REFERENCES orders(id) ON DELETE SET NULL,
    -- Геопозиция, которой клиент поделился в MAX; 0, 0 — не присылал.
    lat        REAL    NOT NULL DEFAULT 0,
    lon        REAL    NOT NULL DEFAULT 0,
    -- Объект, с которым связана заявка (выбран в диалоге с ботом).
    object_id  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_requests_status ON requests(status);

-- Разговор с ботом в MAX: что клиент уже рассказал и на каком он шаге.
-- Хранится в базе, чтобы перезапуск сервера не обрывал заявку на середине.
-- Документ, отправленный клиенту в MAX, и его ответ: согласен (accepted),
-- не устраивает (declined, с причиной в note) или вопрос (question).
CREATE TABLE IF NOT EXISTS document_sends (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    document_id INTEGER NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    max_user_id INTEGER NOT NULL,
    sent_at     TEXT    NOT NULL,
    reply       TEXT    NOT NULL DEFAULT '',
    note        TEXT    NOT NULL DEFAULT '',
    replied_at  TEXT    NOT NULL DEFAULT '',
    -- Задача мастеру по ответу: причина отказа, пришедшая следом, дописывается в неё.
    task_id     INTEGER REFERENCES tasks(id) ON DELETE SET NULL,
    -- Когда бот напомнил о документе, оставшемся без ответа. Напоминание одно.
    reminded_at TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_document_sends_doc ON document_sends(document_id);

CREATE TABLE IF NOT EXISTS max_dialogs (
    user_id         INTEGER PRIMARY KEY,
    name            TEXT    NOT NULL DEFAULT '',
    phone           TEXT    NOT NULL DEFAULT '',
    address         TEXT    NOT NULL DEFAULT '',
    problem         TEXT    NOT NULL DEFAULT '',
    step            TEXT    NOT NULL DEFAULT '',
    history         TEXT    NOT NULL DEFAULT '[]',
    last_request_id INTEGER NOT NULL DEFAULT 0,
    -- Номер подтверждён MAX: пришёл кнопкой «Поделиться контактом» и это
    -- контакт самого собеседника. Только такому номеру бот выдаёт акт сверки.
    phone_verified  INTEGER NOT NULL DEFAULT 0,
    updated_at      TEXT    NOT NULL,
    -- Геопозиция из кнопки «Отправить геопозицию»; 0, 0 — не присылал.
    lat             REAL    NOT NULL DEFAULT 0,
    lon             REAL    NOT NULL DEFAULT 0,
    -- Объект, который клиент выбрал в диалоге с ботом.
    object_id       INTEGER NOT NULL DEFAULT 0
);

-- Задачи/напоминания: follow-up по клиенту или заказу, со сроком и приоритетом.
-- parent_id — подзадачи без ограничения вложенности; удаление родителя
-- поднимает подзадачи уровнем выше (SET NULL), а не стирает их.
CREATE TABLE IF NOT EXISTS tasks (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    client_id  INTEGER REFERENCES clients(id) ON DELETE SET NULL,
    order_id   INTEGER REFERENCES orders(id) ON DELETE SET NULL,
    parent_id  INTEGER REFERENCES tasks(id) ON DELETE SET NULL,
    title      TEXT    NOT NULL,
    note       TEXT    NOT NULL DEFAULT '',
    due_date   TEXT    NOT NULL DEFAULT '',
    done       INTEGER NOT NULL DEFAULT 0,
    priority   TEXT    NOT NULL DEFAULT 'normal',
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tasks_due ON tasks(due_date);
CREATE INDEX IF NOT EXISTS idx_tasks_done ON tasks(done);
CREATE INDEX IF NOT EXISTS idx_tasks_parent ON tasks(parent_id);

-- Журнал действий: кто/что/когда менял в CRM.
CREATE TABLE IF NOT EXISTS audit_log (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    entity_type TEXT    NOT NULL,
    entity_id   INTEGER NOT NULL DEFAULT 0,
    action      TEXT    NOT NULL,
    detail      TEXT    NOT NULL DEFAULT '',
    created_at  TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_log(created_at);

-- Фотографии по заказу: сам файл лежит на диске, в БД только метаданные.
CREATE TABLE IF NOT EXISTS order_photos (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    order_id   INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    token      TEXT    NOT NULL UNIQUE,
    path       TEXT    NOT NULL,
    thumb_path TEXT    NOT NULL DEFAULT '',
    mime       TEXT    NOT NULL,
    size       INTEGER NOT NULL DEFAULT 0,
    width      INTEGER NOT NULL DEFAULT 0,
    height     INTEGER NOT NULL DEFAULT 0,
    caption    TEXT    NOT NULL DEFAULT '',
    sort       INTEGER NOT NULL DEFAULT 0,
    created_at TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_order_photos_order ON order_photos(order_id, sort, id);

-- Снимки готовых работ для витрины сайта. Видны всем, в отличие от фото заказов.
CREATE TABLE IF NOT EXISTS site_works (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    token      TEXT    NOT NULL UNIQUE,
    path       TEXT    NOT NULL,
    thumb_path TEXT    NOT NULL DEFAULT '',
    mime       TEXT    NOT NULL,
    size       INTEGER NOT NULL DEFAULT 0,
    width      INTEGER NOT NULL DEFAULT 0,
    height     INTEGER NOT NULL DEFAULT 0,
    caption    TEXT    NOT NULL DEFAULT '',
    sort       INTEGER NOT NULL DEFAULT 0,
    created_at TEXT    NOT NULL
);

-- Файловый архив: папки и файлы, как в проводнике. Отдельного корневого
-- каталога нет — корень это parent_id/folder_id = NULL: строку под него
-- пришлось бы защищать от переименования и удаления, а толку от неё ноль.
CREATE TABLE IF NOT EXISTS folders (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    parent_id  INTEGER REFERENCES folders(id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_folders_parent ON folders(parent_id, name);

-- Содержимое лежит на диске, здесь — только описание, как и у снимков.
-- Имя файла хранится отдельно от пути: пользователь его переименовывает,
-- а файл на диске остаётся под своим токеном.
CREATE TABLE IF NOT EXISTS stored_files (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    folder_id  INTEGER REFERENCES folders(id) ON DELETE CASCADE,
    token      TEXT    NOT NULL UNIQUE,
    name       TEXT    NOT NULL,
    path       TEXT    NOT NULL,
    mime       TEXT    NOT NULL DEFAULT '',
    size       INTEGER NOT NULL DEFAULT 0,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_stored_files_folder ON stored_files(folder_id, name);

-- Сотрудники. Ставка в копейках: за день при salary_type «day»,
-- оклад за месяц при «month». Неактивный прячется из списков,
-- но его дни и выплаты в кассе остаются.
CREATE TABLE IF NOT EXISTS workers (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT    NOT NULL,
    phone       TEXT    NOT NULL DEFAULT '',
    position    TEXT    NOT NULL DEFAULT '',
    salary_type TEXT    NOT NULL DEFAULT 'day' CHECK (salary_type IN ('day','month')),
    salary_kop  INTEGER NOT NULL DEFAULT 0,
    active      INTEGER NOT NULL DEFAULT 1,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);

-- Отметка о выходе сотрудника на работу. Один день на дату: повторная
-- отметка обновляет заметку, а не плодит дубль.
CREATE TABLE IF NOT EXISTS work_days (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    worker_id  INTEGER NOT NULL REFERENCES workers(id) ON DELETE CASCADE,
    work_date  TEXT    NOT NULL,
    note       TEXT    NOT NULL DEFAULT '',
    created_at TEXT    NOT NULL,
    UNIQUE (worker_id, work_date)
);
CREATE INDEX IF NOT EXISTS idx_work_days_date ON work_days(work_date);

-- Выплаты сотрудникам: аванс или зарплата за месяц work_month («YYYY-MM»).
-- Деньги живут в кассе (cash_op_id), здесь — к какому месяцу и чем они были.
-- Удалили строку в кассе — выплата исчезает вместе с ней (CASCADE), чтобы
-- касса и зарплаты не расходились.
CREATE TABLE IF NOT EXISTS salary_payments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    worker_id   INTEGER NOT NULL REFERENCES workers(id) ON DELETE CASCADE,
    work_month  TEXT    NOT NULL,
    kind        TEXT    NOT NULL DEFAULT 'salary' CHECK (kind IN ('advance','salary')),
    amount_kop  INTEGER NOT NULL,
    paid_on     TEXT    NOT NULL,
    cash_op_id  INTEGER NOT NULL REFERENCES cash_ops(id) ON DELETE CASCADE,
    note        TEXT    NOT NULL DEFAULT '',
    created_at  TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_salary_payments_month ON salary_payments(work_month, worker_id);

-- Дни выплат по умолчанию: аванс — число текущего месяца, зарплата —
-- число следующего. Одна строка.
CREATE TABLE IF NOT EXISTS payroll_settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    advance_day INTEGER NOT NULL DEFAULT 20,
    salary_day  INTEGER NOT NULL DEFAULT 5
);

-- Даты выплат, перенесённые для отдельного месяца (праздники, выходные).
-- Нет строки — действуют дни из payroll_settings.
CREATE TABLE IF NOT EXISTS payroll_dates (
    work_month   TEXT PRIMARY KEY,
    advance_date TEXT NOT NULL,
    salary_date  TEXT NOT NULL
);

-- Объекты (адреса, за которыми закреплены клиенты и заказы). У объекта есть
-- своя папка в «Файлах» (Объекты / <название>): чертежи, сметы, фото.
CREATE TABLE IF NOT EXISTS objects (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL,
    address    TEXT    NOT NULL DEFAULT '',
    note       TEXT    NOT NULL DEFAULT '',
    lat        REAL    NOT NULL DEFAULT 0,
    lon        REAL    NOT NULL DEFAULT 0,
    folder_id  INTEGER REFERENCES folders(id) ON DELETE SET NULL,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_objects_name ON objects(name);

-- Кто из сотрудников работает на объекте. Повторная привязка не нужна:
-- связь либо есть, либо нет.
CREATE TABLE IF NOT EXISTS object_workers (
    object_id  INTEGER NOT NULL REFERENCES objects(id) ON DELETE CASCADE,
    worker_id  INTEGER NOT NULL REFERENCES workers(id) ON DELETE CASCADE,
    created_at TEXT    NOT NULL,
    PRIMARY KEY (object_id, worker_id)
);

-- Сотрудники-получатели уведомлений бота: код входа в MAX и о чём именно
-- писать. Заявки — новым заявкам, ответы — на ответы клиентов по документам.
CREATE TABLE IF NOT EXISTS staff_recipients (
    max_user_id     INTEGER PRIMARY KEY,
    name            TEXT    NOT NULL DEFAULT '',
    created_at      TEXT    NOT NULL,
    notify_requests INTEGER NOT NULL DEFAULT 1,
    notify_replies  INTEGER NOT NULL DEFAULT 1
);

-- QR для оплаты по реквизитам: одна строка на всю базу. Хранится готовая
-- строка 支付 (payload) — её же разбирает приложение в fields.
CREATE TABLE IF NOT EXISTS company_qr (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    payload    TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);

-- Настройки бота MAX: имя, приветствие, стиль ИИ и что бот делает сам.
CREATE TABLE IF NOT EXISTS bot_settings (
    id                INTEGER PRIMARY KEY CHECK (id = 1),
    ai_enabled        INTEGER NOT NULL DEFAULT 1,
    name              TEXT    NOT NULL DEFAULT 'Олег',
    greeting          TEXT    NOT NULL DEFAULT '',
    ai_style          TEXT    NOT NULL DEFAULT '',
    groups_enabled    INTEGER NOT NULL DEFAULT 1,
    reminders_enabled INTEGER NOT NULL DEFAULT 1,
    offer_objects     INTEGER NOT NULL DEFAULT 1,
    ai_provider       TEXT    NOT NULL DEFAULT '',
    ai_providers      TEXT    NOT NULL DEFAULT ''
);
