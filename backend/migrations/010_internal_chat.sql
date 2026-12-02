-- Внутренний чат вместо Telegram: диалоги, сообщения, статус «прочитано», блокировка собеседника;
-- заморозка аккаунта (замороженный не может писать в чат). Скрипт идемпотентен.

-- ---------- Заморозка аккаунта ----------
ALTER TABLE users ADD COLUMN IF NOT EXISTS frozen_at     TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS frozen_reason TEXT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS frozen_by     BIGINT REFERENCES users(id) ON DELETE SET NULL;

-- ---------- Диалоги ----------
-- Один диалог на пару пользователей: user_lo < user_hi (порядок задаёт приложение, CHECK — последний рубеж).
CREATE TABLE IF NOT EXISTS chat_dialogs (
    id              BIGSERIAL PRIMARY KEY,
    user_lo         BIGINT NOT NULL REFERENCES users(id),
    user_hi         BIGINT NOT NULL REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    last_message_id BIGINT,                                         -- NULL — в диалоге ещё нет сообщений
    last_message_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(), -- для сортировки списка диалогов
    CONSTRAINT chat_dialogs_order_chk CHECK (user_lo < user_hi),
    CONSTRAINT chat_dialogs_pair_key  UNIQUE (user_lo, user_hi)
);
CREATE INDEX IF NOT EXISTS idx_chat_dialogs_hi ON chat_dialogs (user_hi, last_message_at DESC);

-- Состояние диалога у каждого из двух участников.
CREATE TABLE IF NOT EXISTS chat_participants (
    dialog_id    BIGINT NOT NULL REFERENCES chat_dialogs(id) ON DELETE CASCADE,
    user_id      BIGINT NOT NULL REFERENCES users(id),
    last_read_id BIGINT NOT NULL DEFAULT 0, -- id последнего прочитанного участником сообщения
    blocked_at   TIMESTAMPTZ,               -- участник заблокировал собеседника
    PRIMARY KEY (dialog_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_chat_participants_user ON chat_participants (user_id);

-- ---------- Сообщения ----------
-- sender_id = NULL — системное сообщение (например, об итогах аукциона).
CREATE TABLE IF NOT EXISTS chat_messages (
    id         BIGSERIAL PRIMARY KEY,
    dialog_id  BIGINT NOT NULL REFERENCES chat_dialogs(id) ON DELETE CASCADE,
    sender_id  BIGINT REFERENCES users(id),
    kind       VARCHAR(8) NOT NULL DEFAULT 'text',
    body       TEXT NOT NULL,
    lot_id     BIGINT,                      -- лот, к которому относится системное сообщение (без FK: лот может быть удалён)
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT chat_messages_kind_chk   CHECK (kind IN ('text', 'system')),
    CONSTRAINT chat_messages_sender_chk CHECK ((kind = 'system') = (sender_id IS NULL)),
    CONSTRAINT chat_messages_body_chk   CHECK (char_length(body) BETWEEN 1 AND 4000)
);
CREATE INDEX IF NOT EXISTS idx_chat_messages_dialog ON chat_messages (dialog_id, id DESC);
