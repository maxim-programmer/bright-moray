-- Рейтинг пользователей, сделки по итогам аукционов и заморозка со сроком.
-- Скрипт идемпотентен.

-- ---------- Рейтинг ----------
-- Новый пользователь получает стартовый буфер (настройка rating_start, по умолчанию 10), чтобы один
-- срыв сделки не замораживал его сразу. Существующим пользователям выдаётся тот же буфер.
ALTER TABLE users ADD COLUMN IF NOT EXISTS rating INTEGER;
UPDATE users SET rating = COALESCE((SELECT value FROM settings WHERE key = 'rating_start'), 10)::integer
WHERE rating IS NULL;
ALTER TABLE users ALTER COLUMN rating SET DEFAULT 10;
ALTER TABLE users ALTER COLUMN rating SET NOT NULL;

-- История изменений рейтинга: каждое изменение — с причиной.
CREATE TABLE IF NOT EXISTS rating_changes (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    delta        INTEGER NOT NULL,
    rating_after INTEGER NOT NULL,
    kind         VARCHAR(32) NOT NULL, -- deal_completed | deal_failed | complaint | admin | …
    reason       TEXT NOT NULL,
    lot_id       BIGINT,               -- без FK: история остаётся и после удаления лота
    complaint_id BIGINT,
    actor_id     BIGINT REFERENCES users(id) ON DELETE SET NULL, -- администратор (ручное изменение, решение по жалобе)
    created_at   TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT rating_changes_delta_chk CHECK (delta <> 0)
);
CREATE INDEX IF NOT EXISTS idx_rating_changes_user ON rating_changes (user_id, created_at DESC, id DESC);

-- ---------- Заморозка со сроком ----------
-- frozen_until — когда заморозка снимется сама (NULL — бессрочно, до решения администратора).
-- frozen_auto — заморожен автоматически из-за низкого рейтинга (срок назначает администратор).
ALTER TABLE users ADD COLUMN IF NOT EXISTS frozen_until TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS frozen_auto BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS idx_users_frozen_until ON users (frozen_until) WHERE frozen_until IS NOT NULL;

-- ---------- Сделки ----------
-- Сделка появляется, когда аукцион завершается с победителем. Состоялась — когда обе стороны
-- подтвердили (или одна подтвердила, а вторая не возразила за 7 суток). Сорвалась — по решению
-- администратора по жалобе «не вышел на связь». Отменена — результат аукциона аннулирован.
CREATE TABLE IF NOT EXISTS deals (
    lot_id              BIGINT PRIMARY KEY REFERENCES lots(id) ON DELETE CASCADE,
    seller_id           BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    buyer_id            BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    price               INTEGER NOT NULL,
    status              VARCHAR(16) NOT NULL DEFAULT 'pending',
    seller_confirmed_at TIMESTAMPTZ,
    buyer_confirmed_at  TIMESTAMPTZ,
    failed_user_id      BIGINT REFERENCES users(id) ON DELETE SET NULL, -- кто сорвал сделку
    created_at          TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    closed_at           TIMESTAMPTZ,
    CONSTRAINT deals_status_chk  CHECK (status IN ('pending', 'completed', 'failed', 'cancelled')),
    CONSTRAINT deals_closed_chk  CHECK ((status = 'pending') = (closed_at IS NULL)),
    CONSTRAINT deals_parties_chk CHECK (seller_id <> buyer_id)
);
CREATE INDEX IF NOT EXISTS idx_deals_seller ON deals (seller_id, status);
CREATE INDEX IF NOT EXISTS idx_deals_buyer ON deals (buyer_id, status);
CREATE INDEX IF NOT EXISTS idx_deals_pending ON deals (created_at) WHERE status = 'pending';

-- Сделки по уже завершённым аукционам с победителем: стороны смогут их подтвердить.
INSERT INTO deals (lot_id, seller_id, buyer_id, price, created_at)
SELECT l.id, l.author_id, w.user_id, w.amount, COALESCE(l.ends_at, l.created_at)
FROM lots l
JOIN LATERAL (SELECT user_id, amount FROM bids WHERE lot_id = l.id ORDER BY amount DESC, id ASC LIMIT 1) w ON true
WHERE l.status = 'finished' AND w.user_id <> l.author_id
ON CONFLICT (lot_id) DO NOTHING;
