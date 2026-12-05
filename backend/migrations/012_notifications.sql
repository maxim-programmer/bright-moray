-- Уведомления пользователей: хранятся в БД и доставляются в реальном времени по WebSocket.
-- Скрипт идемпотентен.

CREATE TABLE IF NOT EXISTS notifications (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type         VARCHAR(32) NOT NULL,
    title        TEXT NOT NULL,
    body         TEXT NOT NULL DEFAULT '',
    -- объект, к которому ведёт уведомление (без FK: лот или жалоба могут быть удалены, а уведомление остаётся)
    lot_id       BIGINT,
    dialog_id    BIGINT,
    complaint_id BIGINT,
    -- Группировка: пока уведомление с тем же ключом не прочитано, новое событие обновляет его
    -- (count + 1, свежий текст), а не создаёт ещё одно. Например, серия «вас перебили» по одному лоту.
    group_key    VARCHAR(100),
    count        INTEGER NOT NULL DEFAULT 1,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(), -- последнее событие группы: по нему сортируется список
    read_at      TIMESTAMPTZ,
    CONSTRAINT notifications_count_chk CHECK (count >= 1)
);

CREATE INDEX IF NOT EXISTS idx_notifications_user ON notifications (user_id, updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_notifications_unread ON notifications (user_id) WHERE read_at IS NULL;
-- одна непрочитанная группа на ключ: сюда упирается INSERT … ON CONFLICT при группировке
CREATE UNIQUE INDEX IF NOT EXISTS uq_notifications_group_unread ON notifications (user_id, group_key)
    WHERE read_at IS NULL AND group_key IS NOT NULL;
-- фоновая очистка старых уведомлений
CREATE INDEX IF NOT EXISTS idx_notifications_updated ON notifications (updated_at);

-- Какие уведомления пользователь отключил (типы). Пустой массив — получать все.
ALTER TABLE users ADD COLUMN IF NOT EXISTS notify_off TEXT[] NOT NULL DEFAULT '{}';
