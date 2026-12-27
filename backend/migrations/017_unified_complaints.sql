-- Единая система жалоб: у жалобы есть категория (общение в чате, аукцион, профиль, прочее), а жалобы на
-- чат из chat_reports переезжают в общую таблицу complaints вместе с доказательствами и ссылками в журнале.
-- Скрипт идемпотентен.
ALTER TABLE complaints ADD COLUMN IF NOT EXISTS category         VARCHAR(16) NOT NULL DEFAULT 'auction';
ALTER TABLE complaints ADD COLUMN IF NOT EXISTS dialog_id        BIGINT REFERENCES chat_dialogs(id); -- категория chat
ALTER TABLE complaints ADD COLUMN IF NOT EXISTS up_to_message_id BIGINT; -- последнее сообщение на момент жалобы: позже написанное администратору недоступно
ALTER TABLE complaints ADD COLUMN IF NOT EXISTS target_username  TEXT;   -- никнейм на момент жалобы: его могут сменить до рассмотрения
ALTER TABLE complaints ALTER COLUMN category DROP DEFAULT;
ALTER TABLE complaints ALTER COLUMN lot_id DROP NOT NULL;               -- лот есть только у жалоб на аукцион
ALTER TABLE complaint_messages ADD COLUMN IF NOT EXISTS lot_id BIGINT;

ALTER TABLE complaints DROP CONSTRAINT IF EXISTS complaints_type_chk;
ALTER TABLE complaints ADD  CONSTRAINT complaints_type_chk CHECK (type IN (
    'no_contact', 'suspicious_bids', 'prohibited_item', 'insult', 'spam', 'fraud', 'bad_username', 'impersonation', 'other'));
ALTER TABLE complaints DROP CONSTRAINT IF EXISTS complaints_category_chk;
ALTER TABLE complaints ADD  CONSTRAINT complaints_category_chk CHECK (category IN ('chat', 'auction', 'profile', 'other'));
ALTER TABLE complaints DROP CONSTRAINT IF EXISTS complaints_subject_chk;
ALTER TABLE complaints ADD  CONSTRAINT complaints_subject_chk CHECK (
    (category = 'auction') = (lot_id IS NOT NULL) AND (category = 'chat') = (dialog_id IS NOT NULL));

DO $$
BEGIN
    IF to_regclass('chat_reports') IS NULL THEN
        RETURN;
    END IF;

    ALTER TABLE complaints ADD COLUMN legacy_report_id BIGINT;

    INSERT INTO complaints (category, type, dialog_id, up_to_message_id, author_id, target_id, description, status,
                            created_at, resolved_at, resolved_by, resolution, legacy_report_id)
    SELECT 'chat', 'other', dialog_id, up_to_message_id, reporter_id, reported_id, reason,
           CASE status WHEN 'resolved' THEN 'accepted' WHEN 'dismissed' THEN 'rejected' ELSE 'open' END,
           created_at, resolved_at, resolved_by, resolution, id
    FROM chat_reports ORDER BY id;

    INSERT INTO complaint_messages (complaint_id, message_id, sender_id, kind, body, lot_id, created_at)
    SELECT c.id, m.message_id, m.sender_id, m.kind, m.body, m.lot_id, m.created_at
    FROM chat_report_messages m JOIN complaints c ON c.legacy_report_id = m.report_id;

    -- журнал: те же события, но с номером жалобы в общей таблице
    UPDATE events e SET
        type = CASE e.type WHEN 'chat.report_created' THEN 'complaint.created'
                           WHEN 'chat.report_resolved' THEN 'complaint.resolved' ELSE e.type END,
        details = CASE e.type
            WHEN 'chat.report_created' THEN jsonb_build_object('category', 'chat', 'type', 'other', 'messages', e.details->'attached')
            WHEN 'chat.report_resolved' THEN jsonb_build_object('category', 'chat', 'type', 'other', 'decision', c.status,
                                                                'comment', COALESCE(c.resolution, ''), 'authorId', c.author_id)
            ELSE e.details - 'reportId' - 'reporterId' - 'reportedId'
                 || jsonb_build_object('authorId', c.author_id, 'targetId', c.target_id) END
            || jsonb_build_object('complaintId', c.id, 'dialogId', c.dialog_id)
    FROM complaints c
    WHERE e.type IN ('chat.report_created', 'chat.report_resolved', 'chat.admin_read')
      AND c.legacy_report_id = (e.details->>'reportId')::bigint;

    ALTER TABLE complaints DROP COLUMN legacy_report_id;
    DROP TABLE chat_report_messages;
    DROP TABLE chat_reports;
END $$;

-- По лоту — одна жалоба от автора (индекс uq_complaints_lot_author), в остальных категориях — одна
-- нерассмотренная жалоба автора на пользователя.
CREATE UNIQUE INDEX IF NOT EXISTS uq_complaints_open ON complaints (author_id, target_id, category)
    WHERE status = 'open' AND category <> 'auction';
CREATE INDEX IF NOT EXISTS idx_complaints_category ON complaints (category, status, created_at);
