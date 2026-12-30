CREATE TABLE IF NOT EXISTS tags (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name VARCHAR(50) NOT NULL,
    slug VARCHAR(50) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT tags_name_not_empty CHECK (char_length(btrim(name)) >= 1),
    CONSTRAINT tags_slug_lowercase CHECK (slug = LOWER(slug) AND char_length(btrim(slug)) >= 1)
);

-- Unik per user (case-insensitive) supaya user berbeda boleh punya nama tag yang sama
CREATE UNIQUE INDEX IF NOT EXISTS idx_tags_user_slug_unique
    ON tags (user_id, LOWER(slug));

CREATE INDEX IF NOT EXISTS idx_tags_user_name
    ON tags (user_id, name);

CREATE TABLE IF NOT EXISTS short_url_tags (
    short_url_id UUID NOT NULL REFERENCES short_urls (id) ON DELETE CASCADE,
    tag_id UUID NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (short_url_id, tag_id)
);

-- Mendukung filter daftar short URL berdasarkan tag
CREATE INDEX IF NOT EXISTS idx_short_url_tags_tag_id
    ON short_url_tags (tag_id, short_url_id);
