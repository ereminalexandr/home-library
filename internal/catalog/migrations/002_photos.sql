-- Свои фотографии книги. Здесь только id: сами файлы хранит media-service
-- (другой сервис, поэтому без внешнего ключа — как и location_id).
ALTER TABLE books
    ADD COLUMN cover_photo_id uuid,   -- обложка
    ADD COLUMN spine_photo_id uuid;   -- корешок: по нему книгу ищут глазами на полке

-- Перед удалением фото проверяем, не ссылается ли на него другая книга.
CREATE INDEX books_cover_photo_idx ON books (cover_photo_id) WHERE cover_photo_id IS NOT NULL;
CREATE INDEX books_spine_photo_idx ON books (spine_photo_id) WHERE spine_photo_id IS NOT NULL;
