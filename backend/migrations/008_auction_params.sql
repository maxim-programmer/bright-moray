-- Параметры аукциона задаёт автор лота при создании, а не администратор.
-- Шаг ставки (step) и длительность (duration_seconds) у лота уже были; добавляем правила продления
-- (антиснайп) и ограничения целостности на все четыре параметра. Скрипт идемпотентен.

-- ---------- Антиснайп у каждого лота ----------
-- window: ставка в последние N секунд до конца аукциона продлевает его;
-- extend: на сколько секунд продлевается. 0 и 0 — продление выключено.
ALTER TABLE lots ADD COLUMN IF NOT EXISTS anti_snipe_window_sec INTEGER;
ALTER TABLE lots ADD COLUMN IF NOT EXISTS anti_snipe_extend_sec INTEGER;

-- Уже существующие лоты сохраняют прежнее поведение: правила, которые до этого были общими
-- (значения администратора из settings, а если их не меняли — 120 с, как было по умолчанию).
-- Окно не может быть длиннее самого аукциона, поэтому у коротких лотов оно обрезается до длительности.
WITH legacy AS (
    SELECT LEAST(GREATEST(COALESCE((SELECT value FROM settings WHERE key = 'anti_snipe_window_sec'), 120), 0), 86400) AS w,
           LEAST(GREATEST(COALESCE((SELECT value FROM settings WHERE key = 'anti_snipe_extend_sec'), 120), 0), 86400) AS e
)
UPDATE lots l SET
    anti_snipe_window_sec = CASE WHEN legacy.w > 0 AND legacy.e > 0
        THEN LEAST(legacy.w, COALESCE(l.duration_seconds, GREATEST(1, EXTRACT(EPOCH FROM (l.ends_at - l.created_at))::bigint)))::integer
        ELSE 0 END,
    anti_snipe_extend_sec = CASE WHEN legacy.w > 0 AND legacy.e > 0 THEN legacy.e::integer ELSE 0 END
FROM legacy
WHERE l.anti_snipe_window_sec IS NULL OR l.anti_snipe_extend_sec IS NULL;

ALTER TABLE lots ALTER COLUMN anti_snipe_window_sec SET NOT NULL;
ALTER TABLE lots ALTER COLUMN anti_snipe_extend_sec SET NOT NULL;

-- ---------- Ограничения ----------
-- Границы здесь — «разумный потолок», а не бизнес-правила: точные (длительность от 1 минуты до 30 суток,
-- шаг и окна продления) проверяет бэкенд (model/auction.go) и форма на фронтенде. Потолок длительности
-- в БД шире — 365 суток: раньше администратор мог разрешить такие аукционы, и старые лоты не должны
-- нарушать ограничение (иначе не обновить даже их статус).

-- Шаг ставки. Шаг свыше 100 000 000 ₽ раньше проверка не пропускала; на случай совсем старых данных — обрезаем.
UPDATE lots SET step = 100000000 WHERE step > 100000000;
ALTER TABLE lots DROP CONSTRAINT IF EXISTS lots_step_chk;
ALTER TABLE lots ADD CONSTRAINT lots_step_chk CHECK (step BETWEEN 1 AND 100000000);

-- Длительность: от секунды до 365 суток
ALTER TABLE lots DROP CONSTRAINT IF EXISTS lots_duration_chk;
ALTER TABLE lots ADD CONSTRAINT lots_duration_chk
    CHECK (duration_seconds IS NULL OR duration_seconds BETWEEN 1 AND 31536000);

-- Антиснайп: до 24 часов; либо оба значения положительны, либо оба нули (продление выключено)
ALTER TABLE lots DROP CONSTRAINT IF EXISTS lots_anti_snipe_chk;
ALTER TABLE lots ADD CONSTRAINT lots_anti_snipe_chk CHECK (
    anti_snipe_window_sec BETWEEN 0 AND 86400
    AND anti_snipe_extend_sec BETWEEN 0 AND 86400
    AND ((anti_snipe_window_sec = 0) = (anti_snipe_extend_sec = 0))
);

-- Окно продления не может быть длиннее самого аукциона
ALTER TABLE lots DROP CONSTRAINT IF EXISTS lots_anti_snipe_window_chk;
ALTER TABLE lots ADD CONSTRAINT lots_anti_snipe_window_chk
    CHECK (duration_seconds IS NULL OR anti_snipe_window_sec <= duration_seconds);

-- ---------- Системные настройки ----------
-- Эти значения больше не настраиваются администратором (и не берутся из ANTI_SNIPE_* в окружении).
DELETE FROM settings WHERE key IN (
    'min_bid_step', 'min_duration_minutes', 'max_duration_minutes', 'default_duration_minutes',
    'anti_snipe_window_sec', 'anti_snipe_extend_sec'
);
