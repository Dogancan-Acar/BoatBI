package store

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/db"
	"tekneturu/backend/internal/domain"
)

// DefaultOperatorID, 0002 migration'ında oluşturulan demo işletme.
var DefaultOperatorID = uuid.MustParse("6f1c2a7e-3b0d-4c55-9a51-2f6c0d1e9a01")

// DefaultOperator, demo admin oturumunun bağlanacağı işletmeyi döndürür.
func (s *Store) DefaultOperator(ctx context.Context) (domain.Operator, error) {
	var op domain.Operator
	err := s.pool.QueryRow(ctx, `
		SELECT id, name FROM operators
		ORDER BY (id = $1) DESC, created_at, id LIMIT 1`, DefaultOperatorID).Scan(&op.ID, &op.Name)
	if isNoRows(err) {
		return op, apperr.NotFound("İşletme bulunamadı. Migration çalıştırıldı mı?")
	}
	return op, err
}

func (s *Store) Operator(ctx context.Context, id uuid.UUID) (domain.Operator, error) {
	var op domain.Operator
	err := s.pool.QueryRow(ctx, `SELECT id, name FROM operators WHERE id = $1`, id).Scan(&op.ID, &op.Name)
	if isNoRows(err) {
		return op, apperr.NotFound("İşletme bulunamadı.")
	}
	return op, err
}

const boatColumns = `b.id, b.operator_id, o.name, b.name, b.slug, b.capacity, b.is_active, b.created_at`

func scanBoat(row interface{ Scan(...any) error }) (domain.Boat, error) {
	var b domain.Boat
	err := row.Scan(&b.ID, &b.OperatorID, &b.OperatorName, &b.Name, &b.Slug, &b.Capacity, &b.IsActive, &b.CreatedAt)
	return b, err
}

func (s *Store) ListBoats(ctx context.Context, operatorID uuid.UUID) ([]domain.Boat, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+boatColumns+`
		FROM boats b JOIN operators o ON o.id = b.operator_id
		WHERE b.operator_id = $1 ORDER BY b.created_at, b.name`, operatorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Boat{}
	for rows.Next() {
		b, err := scanBoat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// BoatForOperator, başka işletmenin teknesi için de not_found döndürür.
func (s *Store) BoatForOperator(ctx context.Context, operatorID, boatID uuid.UUID) (domain.Boat, error) {
	b, err := scanBoat(s.pool.QueryRow(ctx, `SELECT `+boatColumns+`
		FROM boats b JOIN operators o ON o.id = b.operator_id
		WHERE b.id = $1 AND b.operator_id = $2`, boatID, operatorID))
	if isNoRows(err) {
		return b, apperr.NotFound("Tekne bulunamadı.")
	}
	return b, err
}

// PublicBoat, yalnız aktif tekneyi slug ile döndürür.
func (s *Store) PublicBoat(ctx context.Context, slug string) (domain.Boat, error) {
	b, err := scanBoat(s.pool.QueryRow(ctx, `SELECT `+boatColumns+`
		FROM boats b JOIN operators o ON o.id = b.operator_id
		WHERE b.slug = $1 AND b.is_active`, slug))
	if isNoRows(err) {
		return b, apperr.NotFound("Tekne bulunamadı.")
	}
	return b, err
}

// CreateBoat, isimden slug üretir; çakışmada -2, -3 ... ekler.
func (s *Store) CreateBoat(ctx context.Context, operatorID uuid.UUID, name string, capacity int) (domain.Boat, error) {
	base := domain.Slugify(name)
	for i := 1; i <= 50; i++ {
		slug := base
		if i > 1 {
			slug = fmt.Sprintf("%s-%d", base, i)
		}
		var id uuid.UUID
		err := s.pool.QueryRow(ctx, `
			INSERT INTO boats (operator_id, name, slug, capacity)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (slug) DO NOTHING
			RETURNING id`, operatorID, name, slug, capacity).Scan(&id)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return domain.Boat{}, err
		}
		return s.BoatForOperator(ctx, operatorID, id)
	}
	return domain.Boat{}, apperr.Conflict("Bu isimle tekne oluşturulamadı; lütfen farklı bir isim deneyin.")
}

// --- Kampanyalar ---

const campaignColumns = `c.id, c.boat_id, c.name, c.kind, c.discount_percent, c.start_date, c.end_date`

func scanCampaign(row interface{ Scan(...any) error }) (domain.Campaign, error) {
	var c domain.Campaign
	err := row.Scan(&c.ID, &c.BoatID, &c.Name, &c.Kind, &c.DiscountPercent, &c.StartDate, &c.EndDate)
	return c, err
}

func (s *Store) ListCampaigns(ctx context.Context, operatorID uuid.UUID, boatID *uuid.UUID) ([]domain.Campaign, error) {
	w := &where{}
	w.add("b.operator_id = ?", operatorID)
	if boatID != nil {
		w.add("c.boat_id = ?", *boatID)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+campaignColumns+`
		FROM campaigns c JOIN boats b ON b.id = c.boat_id`+w.sql()+`
		ORDER BY c.start_date DESC, c.name`, w.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Campaign{}
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CampaignForOperator(ctx context.Context, operatorID, campaignID uuid.UUID) (domain.Campaign, error) {
	c, err := scanCampaign(s.pool.QueryRow(ctx, `SELECT `+campaignColumns+`
		FROM campaigns c JOIN boats b ON b.id = c.boat_id
		WHERE c.id = $1 AND b.operator_id = $2`, campaignID, operatorID))
	if isNoRows(err) {
		return c, apperr.NotFound("Kampanya bulunamadı.")
	}
	return c, err
}

func (s *Store) CreateCampaign(ctx context.Context, operatorID uuid.UUID, c domain.Campaign) (domain.Campaign, error) {
	if _, err := s.BoatForOperator(ctx, operatorID, c.BoatID); err != nil {
		return c, err
	}
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO campaigns (boat_id, name, kind, discount_percent, start_date, end_date)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		c.BoatID, c.Name, c.Kind, c.DiscountPercent, c.StartDate, c.EndDate).Scan(&id)
	if err != nil {
		if db.IsUniqueViolation(err) {
			return c, apperr.Conflict("Kampanya zaten mevcut.")
		}
		return c, err
	}
	return s.CampaignForOperator(ctx, operatorID, id)
}
