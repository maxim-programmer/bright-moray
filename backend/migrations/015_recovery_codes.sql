-- Восстановление доступа: одноразовые коды восстановления, отзыв уже выданных access-токенов.
-- Скрипт идемпотентен.

-- Коды выдаются при регистрации (и заново — по запросу пользователя в настройках, с паролем).
-- Хранится только SHA-256 хеш кода; использованный код помечается used_at и второй раз не подходит.
CREATE TABLE IF NOT EXISTS recovery_codes (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash  BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    used_at    TIMESTAMPTZ,
    CONSTRAINT recovery_codes_hash_len_chk CHECK (octet_length(code_hash) = 32),
    CONSTRAINT recovery_codes_hash_uq UNIQUE (user_id, code_hash)
);
CREATE INDEX IF NOT EXISTS idx_recovery_codes_unused ON recovery_codes (user_id) WHERE used_at IS NULL;

-- Access-токены (JWT) без состояния живут до 15 минут. Чтобы после сброса или смены пароля и «выйти везде»
-- старые токены перестали действовать сразу, запоминаем момент отзыва: токен, выпущенный раньше (iat), отвергается.
ALTER TABLE users ADD COLUMN IF NOT EXISTS tokens_valid_after TIMESTAMPTZ;

-- Новая причина отзыва refresh-токенов: восстановление доступа по коду.
ALTER TABLE refresh_tokens DROP CONSTRAINT IF EXISTS refresh_tokens_reason_chk;
ALTER TABLE refresh_tokens ADD CONSTRAINT refresh_tokens_reason_chk CHECK (revoked_reason IS NULL OR revoked_reason IN
    ('logout', 'logout_all', 'password_change', 'reuse_detected', 'relogin', 'blocked', 'password_reset'));
