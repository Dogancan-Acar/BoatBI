-- İşletme başına admin hesapları. Parola yalnız bcrypt hash olarak saklanır.
-- Ortam değişkenindeki demo admin (ADMIN_USERNAME/ADMIN_PASSWORD) varsayılan işletmeye bağlı kalır.
CREATE TABLE admin_users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    operator_id   uuid NOT NULL REFERENCES operators(id) ON DELETE RESTRICT,
    username      text NOT NULL UNIQUE CHECK (username ~ '^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$'),
    password_hash text NOT NULL CHECK (password_hash LIKE '$2%'),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX admin_users_operator_idx ON admin_users (operator_id);
