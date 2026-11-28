-- Несколько фото у лота.
-- Сами файлы лежат вне БД (том UPLOAD_DIR), здесь только пути к ним.
-- Скрипт идемпотентен: повторный запуск ничего не меняет.

CREATE TABLE IF NOT EXISTS lot_images (
    id         BIGSERIAL PRIMARY KEY,
    lot_id     BIGINT NOT NULL REFERENCES lots(id) ON DELETE CASCADE,
    path       VARCHAR(500) NOT NULL, -- фото целиком: /uploads/<имя>
    thumb_path VARCHAR(500) NOT NULL, -- миниатюра для каталога
    position   SMALLINT NOT NULL,     -- порядок в галерее; 0 — главное фото
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT lot_images_position_chk CHECK (position >= 0),
    -- DEFERRABLE: при перестановке позиции меняются по одной, проверка — при коммите
    CONSTRAINT lot_images_lot_position_key UNIQUE (lot_id, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX IF NOT EXISTS idx_lot_images_path ON lot_images (path);

-- Главное фото лота дублируется в lots (image + image_thumb), чтобы каталог и списки
-- не делали JOIN. Источник правды — lot_images: при любом изменении фото колонки обновляются
-- в той же транзакции.
ALTER TABLE lots ADD COLUMN IF NOT EXISTS image_thumb VARCHAR(500) NOT NULL DEFAULT '';

-- Существующие лоты: их единственная картинка становится главным фото.
-- Миниатюры у старых файлов нет, поэтому в её роли выступает сам файл.
INSERT INTO lot_images (lot_id, path, thumb_path, position)
SELECT l.id, l.image, l.image, 0
FROM lots l
WHERE NOT EXISTS (SELECT 1 FROM lot_images li WHERE li.lot_id = l.id);

UPDATE lots SET image_thumb = image WHERE image_thumb = '';
