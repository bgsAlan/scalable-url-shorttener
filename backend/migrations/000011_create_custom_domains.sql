CREATE TABLE IF NOT EXISTS custom_domains (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    domain VARCHAR(255) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    verification_token VARCHAR(128) NOT NULL,
    verified_at TIMESTAMPTZ,
    last_checked_at TIMESTAMPTZ,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT custom_domains_domain_lowercase CHECK (domain = LOWER(domain) AND char_length(btrim(domain)) >= 3),
    CONSTRAINT custom_domains_status_check CHECK (status IN ('pending', 'verified', 'failed')),
    CONSTRAINT custom_domains_token_not_empty CHECK (char_length(btrim(verification_token)) >= 8)
);

-- Satu hostname hanya boleh terdaftar pada satu akun
CREATE UNIQUE INDEX IF NOT EXISTS idx_custom_domains_domain_lower_unique
    ON custom_domains (LOWER(domain));

CREATE INDEX IF NOT EXISTS idx_custom_domains_user_created
    ON custom_domains (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_custom_domains_verified_domain
    ON custom_domains (LOWER(domain))
    WHERE status = 'verified';

ALTER TABLE short_urls
    ADD COLUMN IF NOT EXISTS domain_id UUID REFERENCES custom_domains (id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_short_urls_domain_id
    ON short_urls (domain_id)
    WHERE domain_id IS NOT NULL;

-- Ganti unique index global agar short code yang sama bisa dipakai di custom domain berbeda,
-- sambil tetap unik di domain default (domain_id IS NULL).
DROP INDEX IF EXISTS idx_short_urls_code_lower_unique;

CREATE UNIQUE INDEX IF NOT EXISTS idx_short_urls_default_code_lower_unique
    ON short_urls (LOWER(code))
    WHERE domain_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_short_urls_domain_code_lower_unique
    ON short_urls (domain_id, LOWER(code))
    WHERE domain_id IS NOT NULL;
