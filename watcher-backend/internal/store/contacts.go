package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/tercia/watcher-backend/internal/domain"
)

type existingContactState struct {
	FullName   string
	Phone      string
	Email      string
	Department string
	JobTitle   string
	Active     bool
}

func (s *Store) SyncCorporateContacts(ctx context.Context, fullSync bool, contacts []domain.ADSyncContactInput) (created, updated, deactivated int, err error) {
	err = s.InTx(ctx, func(tx *Store) error {
		rows, err := tx.q.Query(ctx, `
			SELECT COALESCE(ad_object_guid, ''), display_name, COALESCE(phone_mobile, ''), COALESCE(email, ''),
			       COALESCE(department, ''), COALESCE(title, ''), active
			FROM corporate_contacts
		`)
		if err != nil {
			return fmt.Errorf("consultando contactos corporativos: %w", err)
		}
		existing := make(map[string]existingContactState)
		for rows.Next() {
			var extID string
			var st existingContactState
			if err := rows.Scan(&extID, &st.FullName, &st.Phone, &st.Email, &st.Department, &st.JobTitle, &st.Active); err != nil {
				rows.Close()
				return fmt.Errorf("leyendo contacto existente: %w", err)
			}
			existing[extID] = st
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("iterando contactos existentes: %w", err)
		}
		rows.Close()

		seen := make(map[string]struct{}, len(contacts))
		for _, c := range contacts {
			extID := strings.TrimSpace(c.ExternalID)
			fullName := strings.TrimSpace(c.FullName)
			if extID == "" || fullName == "" {
				continue
			}
			seen[extID] = struct{}{}

			phone := strings.TrimSpace(c.Phone)
			email := strings.TrimSpace(c.Email)
			dept := strings.TrimSpace(c.Department)
			title := strings.TrimSpace(c.JobTitle)

			prev, ok := existing[extID]
			if !ok {
				if _, err := tx.q.Exec(ctx, `
					INSERT INTO corporate_contacts (ad_object_guid, display_name, phone_mobile, email, department, title, active, updated_at)
					VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, ''), true, now())
				`, extID, fullName, phone, email, dept, title); err != nil {
					return fmt.Errorf("insertando contacto %s: %w", extID, err)
				}
				created++
				continue
			}

			if !prev.Active ||
				prev.FullName != fullName ||
				prev.Phone != phone ||
				prev.Email != email ||
				prev.Department != dept ||
				prev.JobTitle != title {
				if _, err := tx.q.Exec(ctx, `
					UPDATE corporate_contacts
					SET display_name = $2,
					    phone_mobile = NULLIF($3, ''),
					    email = NULLIF($4, ''),
					    department = NULLIF($5, ''),
					    title = NULLIF($6, ''),
					    active = true,
					    updated_at = now()
					WHERE ad_object_guid = $1
				`, extID, fullName, phone, email, dept, title); err != nil {
					return fmt.Errorf("actualizando contacto %s: %w", extID, err)
				}
				updated++
			}
		}

		if fullSync {
			toDeactivate := make([]string, 0)
			for extID, st := range existing {
				if !st.Active {
					continue
				}
				if _, ok := seen[extID]; !ok {
					toDeactivate = append(toDeactivate, extID)
				}
			}
			if len(toDeactivate) > 0 {
				tag, err := tx.q.Exec(ctx, `
					UPDATE corporate_contacts
					SET active = false, updated_at = now()
					WHERE ad_object_guid = ANY($1::text[]) AND active = true
				`, toDeactivate)
				if err != nil {
					return fmt.Errorf("desactivando contactos ausentes: %w", err)
				}
				deactivated = int(tag.RowsAffected())
			}
		}

		return nil
	})
	return created, updated, deactivated, err
}

func (s *Store) ListCorporateContacts(ctx context.Context, onlyActive bool) ([]domain.CorporateContact, error) {
	query := `
		SELECT id::text, COALESCE(ad_object_guid, ''), display_name, COALESCE(phone_mobile, ''), COALESCE(email, ''),
		       COALESCE(department, ''), COALESCE(title, ''), active, updated_at
		FROM corporate_contacts
	`
	if onlyActive {
		query += " WHERE active = true"
	}
	query += " ORDER BY display_name ASC, ad_object_guid ASC"

	rows, err := s.q.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listando contactos corporativos: %w", err)
	}
	defer rows.Close()

	out := []domain.CorporateContact{}
	for rows.Next() {
		var c domain.CorporateContact
		if err := rows.Scan(
			&c.ID, &c.ExternalID, &c.FullName, &c.Phone, &c.Email,
			&c.Department, &c.JobTitle, &c.Active, &c.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("escaneando contacto corporativo: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) ListAllDeviceIDs(ctx context.Context) ([]string, error) {
	rows, err := s.q.Query(ctx, `SELECT id::text FROM devices`)
	if err != nil {
		return nil, fmt.Errorf("listando dispositivos activos: %w", err)
	}
	defer rows.Close()

	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}