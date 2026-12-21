CREATE TABLE IF NOT EXISTS users (
    id            SERIAL PRIMARY KEY,
    full_name     VARCHAR(120) NOT NULL,
    email         VARCHAR(150) NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    account_type  VARCHAR(20) NOT NULL DEFAULT 'INDIVIDUAL'
                  CHECK (account_type IN ('INDIVIDUAL', 'CORPORATE')),
    is_verified   BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_lower ON users (LOWER(email));

CREATE TABLE IF NOT EXISTS company_profiles (
    id           SERIAL PRIMARY KEY,
    user_id      INTEGER NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    company_name VARCHAR(150) NOT NULL,
    tax_number   VARCHAR(20) NOT NULL UNIQUE,
    tax_office   VARCHAR(100) NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS transactions (
    id              SERIAL PRIMARY KEY,
    user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title           VARCHAR(120) NOT NULL,
    amount          NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    type            VARCHAR(10) NOT NULL CHECK (type IN ('INCOME', 'EXPENSE')),
    category        VARCHAR(50) NOT NULL DEFAULT 'Genel',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    currency        VARCHAR(3) NOT NULL DEFAULT 'TRY',
    original_amount NUMERIC(15, 2),
    exchange_rate   NUMERIC(15, 6) NOT NULL DEFAULT 1.000000
);

ALTER TABLE transactions
    ADD COLUMN IF NOT EXISTS currency VARCHAR(3) NOT NULL DEFAULT 'TRY',
    ADD COLUMN IF NOT EXISTS original_amount NUMERIC(15, 2),
    ADD COLUMN IF NOT EXISTS exchange_rate NUMERIC(15, 6) NOT NULL DEFAULT 1.000000;

UPDATE transactions SET original_amount = amount WHERE original_amount IS NULL;

CREATE INDEX IF NOT EXISTS idx_transactions_user_created ON transactions (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS category_limits (
    id            SERIAL PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category      VARCHAR(50) NOT NULL,
    monthly_limit NUMERIC(12, 2) NOT NULL CHECK (monthly_limit > 0),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_category_limits_user_cat UNIQUE (user_id, category)
);

CREATE TABLE IF NOT EXISTS recurring_expenses (
    id                 SERIAL PRIMARY KEY,
    user_id            INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title              VARCHAR(120) NOT NULL,
    vendor             VARCHAR(100) NOT NULL DEFAULT '',
    amount             NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    type               VARCHAR(10) NOT NULL DEFAULT 'EXPENSE'
                       CHECK (type IN ('INCOME', 'EXPENSE')),
    category           VARCHAR(50) NOT NULL DEFAULT 'Genel',
    due_day            SMALLINT NOT NULL CHECK (due_day BETWEEN 1 AND 31),
    last_applied_month VARCHAR(7) NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_recurring_user_day ON recurring_expenses (user_id, due_day);

CREATE TABLE IF NOT EXISTS excel_exports (
    id           SERIAL PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    export_month VARCHAR(7) NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_excel_exports_user_month ON excel_exports (user_id, export_month);


CREATE TABLE IF NOT EXISTS savings_goals (
    id             SERIAL PRIMARY KEY,
    user_id        INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title          VARCHAR(120) NOT NULL,
    target_amount  NUMERIC(12, 2) NOT NULL CHECK (target_amount > 0),
    current_amount NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (current_amount >= 0),
    completed_at   TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_savings_goals_user ON savings_goals (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS user_badges (
    id         SERIAL PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    badge_code VARCHAR(50) NOT NULL,
    earned_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_user_badges UNIQUE (user_id, badge_code)
);

CREATE INDEX IF NOT EXISTS idx_user_badges_user ON user_badges (user_id);
