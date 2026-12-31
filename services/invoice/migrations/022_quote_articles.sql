-- A quote position can stand for several concrete items: an equipment type or a
-- set. The items are only chosen when the project is made from the quote.
ALTER TABLE quote_items ADD COLUMN article_kind TEXT, ADD COLUMN article_id UUID,
    ADD CONSTRAINT quote_items_article CHECK ((article_kind IS NULL) = (article_id IS NULL) AND (article_kind IS NULL OR article_kind IN ('device', 'type', 'set')));
