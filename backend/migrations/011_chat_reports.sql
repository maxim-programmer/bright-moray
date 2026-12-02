-- Жалобы на диалоги. К жалобе прикрепляются последние сообщения (копия на момент подачи),
-- а администратор читает переписку только при наличии жалобы; каждое чтение пишется в журнал событий.
-- Скрипт идемпотентен.
CREATE TABLE IF NOT EXISTS chat_reports (
    id               BIGSERIAL PRIMARY KEY,
    dialog_id        BIGINT NOT NULL REFERENCES chat_dialogs(id),
    reporter_id      BIGINT NOT NULL REFERENCES users(id),
    reported_id      BIGINT NOT NULL REFERENCES users(id),
    reason           TEXT NOT NULL,
    up_to_message_id BIGINT NOT NULL,                -- последнее сообщение диалога на момент жалобы: позже написанное админу недоступно
    status           VARCHAR(16) NOT NULL DEFAULT 'open',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    resolved_at      TIMESTAMPTZ,
    resolved_by      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    resolution       TEXT,
    CONSTRAINT chat_reports_status_chk   CHECK (status IN ('open', 'resolved', 'dismissed')),
    CONSTRAINT chat_reports_parties_chk  CHECK (reporter_id <> reported_id),
    CONSTRAINT chat_reports_resolved_chk CHECK ((status = 'open') = (resolved_at IS NULL)),
    CONSTRAINT chat_reports_reason_chk   CHECK (char_length(reason) BETWEEN 1 AND 1000)
);
-- от одного человека на один диалог — одна нерассмотренная жалоба
CREATE UNIQUE INDEX IF NOT EXISTS uq_chat_reports_open ON chat_reports (reporter_id, dialog_id) WHERE status = 'open';
CREATE INDEX IF NOT EXISTS idx_chat_reports_status   ON chat_reports (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_chat_reports_reported ON chat_reports (reported_id);

-- Доказательства: копии последних сообщений на момент подачи жалобы.
CREATE TABLE IF NOT EXISTS chat_report_messages (
    report_id  BIGINT NOT NULL REFERENCES chat_reports(id) ON DELETE CASCADE,
    message_id BIGINT NOT NULL,                      -- id исходного сообщения
    sender_id  BIGINT REFERENCES users(id),
    kind       VARCHAR(8) NOT NULL,
    body       TEXT NOT NULL,
    lot_id     BIGINT,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (report_id, message_id)
);
