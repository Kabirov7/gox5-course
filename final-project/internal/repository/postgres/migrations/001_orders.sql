CREATE TABLE orders (
    id text COLLATE "C" PRIMARY KEY,
    items json NOT NULL CHECK (json_array_length(items) > 0),
    total_price bigint NOT NULL CHECK (total_price > 0),
    status text NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    created_at timestamptz NOT NULL
);

CREATE INDEX orders_created_at_id_idx ON orders (created_at, id);

CREATE TABLE order_status_history (
    order_id text COLLATE "C" NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position integer NOT NULL CHECK (position > 0),
    status text NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    changed_at timestamptz NOT NULL,
    PRIMARY KEY (order_id, position)
);
