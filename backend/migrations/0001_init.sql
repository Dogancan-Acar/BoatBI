-- Tekne Turu temel şema. Para alanları integer kuruş, tarihler Europe/Istanbul günü (date),
-- oluşturma zamanları UTC (timestamptz).

CREATE TABLE operators (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 120),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE boats (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    operator_id uuid NOT NULL REFERENCES operators(id) ON DELETE RESTRICT,
    name        text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 80),
    slug        text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    capacity    integer NOT NULL CHECK (capacity > 0 AND capacity <= 500),
    is_active   boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX boats_operator_idx ON boats (operator_id);

CREATE TABLE campaigns (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    boat_id          uuid NOT NULL REFERENCES boats(id) ON DELETE RESTRICT,
    name             text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 80),
    kind             text NOT NULL CHECK (kind IN ('weekday_discount', 'early_booking', 'group', 'other')),
    discount_percent integer NOT NULL CHECK (discount_percent BETWEEN 0 AND 100),
    start_date       date NOT NULL,
    end_date         date NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date)
);
CREATE INDEX campaigns_boat_idx ON campaigns (boat_id);

CREATE TABLE trips (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    boat_id             uuid NOT NULL REFERENCES boats(id) ON DELETE RESTRICT,
    trip_date           date NOT NULL,
    capacity_snapshot   integer NOT NULL CHECK (capacity_snapshot > 0 AND capacity_snapshot <= 500),
    current_price_kurus bigint NOT NULL CHECK (current_price_kurus >= 0),
    campaign_id         uuid REFERENCES campaigns(id) ON DELETE SET NULL,
    status              text NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled', 'completed', 'cancelled')),
    weather_category    text CHECK (weather_category IN ('sunny', 'partly_cloudy', 'cloudy', 'windy', 'rainy')),
    temperature_c       integer CHECK (temperature_c BETWEEN -30 AND 60),
    wind_kmh            integer CHECK (wind_kmh BETWEEN 0 AND 250),
    holiday             boolean NOT NULL DEFAULT false,
    data_origin         text NOT NULL DEFAULT 'app' CHECK (data_origin IN ('synthetic', 'real', 'app')),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (boat_id, trip_date)
);
CREATE INDEX trips_date_idx ON trips (trip_date);

CREATE TABLE reservations (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    trip_id          uuid NOT NULL REFERENCES trips(id) ON DELETE RESTRICT,
    reference        text NOT NULL UNIQUE,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    passenger_count  integer NOT NULL CHECK (passenger_count > 0),
    unit_price_kurus bigint NOT NULL CHECK (unit_price_kurus >= 0),
    campaign_id      uuid REFERENCES campaigns(id) ON DELETE SET NULL,
    source           text NOT NULL CHECK (source IN ('qr', 'phone', 'walk_in', 'historical')),
    status           text NOT NULL DEFAULT 'confirmed' CHECK (status IN ('confirmed', 'cancelled', 'completed', 'no_show')),
    attended_count   integer CHECK (attended_count >= 0 AND attended_count <= passenger_count)
);
CREATE INDEX reservations_trip_idx ON reservations (trip_id, status);
CREATE INDEX reservations_created_idx ON reservations (created_at);

CREATE TABLE trip_costs (
    trip_id     uuid PRIMARY KEY REFERENCES trips(id) ON DELETE CASCADE,
    fuel_kurus  bigint NOT NULL DEFAULT 0 CHECK (fuel_kurus >= 0),
    food_kurus  bigint NOT NULL DEFAULT 0 CHECK (food_kurus >= 0),
    staff_kurus bigint NOT NULL DEFAULT 0 CHECK (staff_kurus >= 0),
    other_kurus bigint NOT NULL DEFAULT 0 CHECK (other_kurus >= 0),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ai_reports (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    boat_id               uuid NOT NULL REFERENCES boats(id) ON DELETE CASCADE,
    requested_range_start date NOT NULL,
    requested_range_end   date NOT NULL,
    forecast_date         date,
    summary_hash          text NOT NULL,
    model_name            text,
    input_summary         jsonb NOT NULL,
    output_json           jsonb NOT NULL,
    source                text NOT NULL CHECK (source IN ('llm', 'rules')),
    fallback_reason       text CHECK (fallback_reason IN ('not_configured', 'timeout', 'quota', 'auth', 'invalid_response', 'error')),
    created_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_reports_lookup_idx ON ai_reports (boat_id, summary_hash, created_at DESC);
CREATE INDEX ai_reports_latest_idx ON ai_reports (boat_id, created_at DESC);
