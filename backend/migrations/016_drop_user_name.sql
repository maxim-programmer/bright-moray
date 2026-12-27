-- Имя пользователя убрано: остаётся только никнейм (username), он уникален и виден всем.
-- Скрипт идемпотентен.
ALTER TABLE users DROP COLUMN IF EXISTS name;

-- В журнале событий имя тоже больше не хранится.
UPDATE events SET details = details - 'name'
WHERE type IN ('user.registered', 'admin.cli_created') AND details ? 'name';
