-- Telegram больше не хранится: связь между участниками идёт через чат внутри платформы.
-- Убираем колонку и её индексы (вместе с колонкой они удаляются сами, но явно — надёжнее).
-- Скрипт идемпотентен.
DROP INDEX IF EXISTS uq_users_telegram_lower;
DROP INDEX IF EXISTS idx_users_telegram;
ALTER TABLE users DROP COLUMN IF EXISTS telegram;

-- Telegram, записанный в журнал событий при создании администратора командой make admin-create
UPDATE events SET details = details - 'telegram' WHERE type = 'admin.cli_created';
