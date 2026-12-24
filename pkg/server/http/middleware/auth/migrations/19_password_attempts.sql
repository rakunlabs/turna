-- failed password attempts per account, shared by every replica
CREATE TABLE IF NOT EXISTS auth_password_attempts (
    id TEXT PRIMARY KEY,
    failures INTEGER NOT NULL,
    locked_until TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS auth_password_attempts_updated_at_idx ON auth_password_attempts (updated_at);
