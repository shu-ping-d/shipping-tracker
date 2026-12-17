CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    password_hash text NOT NULL,
    display_name  text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE workspaces (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name            text NOT NULL,
    invite_code     text NOT NULL UNIQUE,
    rate_cents      int NOT NULL DEFAULT 100 CHECK (rate_cents >= 0),
    currency_symbol text NOT NULL DEFAULT '£',
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE workspace_members (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role         text NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'member')),
    joined_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);

CREATE TABLE settlements (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    total_cents  int NOT NULL CHECK (total_cents >= 0),
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    undone_at    timestamptz
);

CREATE TABLE shipments (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id   uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    title          text,
    note           text NOT NULL DEFAULT '',
    status         text NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending', 'shipped', 'done')),
    item_photo_key text,
    qr_photo_key   text,
    proof_photo_key text,
    fee_cents      int NOT NULL DEFAULT 100 CHECK (fee_cents >= 0),
    shipment_date  date NOT NULL DEFAULT CURRENT_DATE,
    completed_at   timestamptz,
    settlement_id  uuid REFERENCES settlements(id),
    created_by     uuid NOT NULL REFERENCES users(id),
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE expenses (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    title           text NOT NULL,
    amount_cents    int NOT NULL CHECK (amount_cents > 0),
    expense_date    date NOT NULL DEFAULT CURRENT_DATE,
    receipt_photo_key text,
    settlement_id   uuid REFERENCES settlements(id),
    created_by      uuid NOT NULL REFERENCES users(id),
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE comments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    shipment_id  uuid REFERENCES shipments(id) ON DELETE CASCADE,
    author_id    uuid NOT NULL REFERENCES users(id),
    body         text NOT NULL CHECK (length(trim(body)) > 0),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_shipments_workspace_status
    ON shipments (workspace_id, status);
CREATE INDEX idx_shipments_workspace_date
    ON shipments (workspace_id, shipment_date);
CREATE INDEX idx_expenses_workspace_date
    ON expenses (workspace_id, expense_date);
CREATE INDEX idx_comments_workspace_created
    ON comments (workspace_id, created_at);
CREATE INDEX idx_comments_shipment
    ON comments (shipment_id) WHERE shipment_id IS NOT NULL;