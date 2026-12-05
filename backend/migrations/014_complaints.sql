-- Жалобы на пользователей и лоты после окончания аукциона и их рассмотрение администратором.
-- Скрипт идемпотентен.
CREATE TABLE IF NOT EXISTS complaints (
    id            BIGSERIAL PRIMARY KEY,
    lot_id        BIGINT NOT NULL REFERENCES lots(id) ON DELETE CASCADE,
    author_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE, -- кто жалуется
    target_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE, -- на кого жалуются
    type          VARCHAR(32) NOT NULL,
    description   TEXT NOT NULL,
    status        VARCHAR(16) NOT NULL DEFAULT 'open',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    resolved_at   TIMESTAMPTZ,
    resolved_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    resolution    TEXT,         -- комментарий администратора (виден обеим сторонам)
    rating_delta  INTEGER,      -- сколько списано с нарушителя (NULL — не списывали)
    sanction      VARCHAR(16),  -- freeze | block | NULL
    sanction_until TIMESTAMPTZ, -- срок заморозки (NULL — бессрочно)
    CONSTRAINT complaints_type_chk     CHECK (type IN ('no_contact', 'suspicious_bids', 'prohibited_item', 'other')),
    CONSTRAINT complaints_status_chk   CHECK (status IN ('open', 'accepted', 'rejected')),
    CONSTRAINT complaints_parties_chk  CHECK (author_id <> target_id),
    CONSTRAINT complaints_resolved_chk CHECK ((status = 'open') = (resolved_at IS NULL)),
    CONSTRAINT complaints_desc_chk     CHECK (char_length(description) BETWEEN 1 AND 2000),
    CONSTRAINT complaints_sanction_chk CHECK (sanction IS NULL OR sanction IN ('freeze', 'block'))
);
-- одна жалоба на сделку (лот) от одного автора — даже отклонённая: повторно подать нельзя
CREATE UNIQUE INDEX IF NOT EXISTS uq_complaints_lot_author ON complaints (lot_id, author_id);
CREATE INDEX IF NOT EXISTS idx_complaints_status ON complaints (status, created_at);
CREATE INDEX IF NOT EXISTS idx_complaints_target ON complaints (target_id, status);
CREATE INDEX IF NOT EXISTS idx_complaints_author ON complaints (author_id, created_at DESC);

-- Скриншоты (загружаются через /api/uploads).
CREATE TABLE IF NOT EXISTS complaint_images (
    complaint_id BIGINT NOT NULL REFERENCES complaints(id) ON DELETE CASCADE,
    position     SMALLINT NOT NULL,
    path         TEXT NOT NULL,
    thumb_path   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (complaint_id, position)
);
CREATE INDEX IF NOT EXISTS idx_complaint_images_path ON complaint_images (path);

-- Фрагмент переписки сторон: копия последних сообщений на момент подачи (переписку потом можно удалить
-- или продолжить — доказательство не меняется).
CREATE TABLE IF NOT EXISTS complaint_messages (
    complaint_id BIGINT NOT NULL REFERENCES complaints(id) ON DELETE CASCADE,
    message_id   BIGINT NOT NULL,
    sender_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    kind         VARCHAR(8) NOT NULL,
    body         TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (complaint_id, message_id)
);
