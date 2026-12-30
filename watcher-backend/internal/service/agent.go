package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/auth"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/doorbell"
	"github.com/tercia/watcher-backend/internal/store"
)

type AgentService struct {
	store *store.Store
	hub   *doorbell.Hub
}

func NewAgentService(st *store.Store, hub *doorbell.Hub) *AgentService {
	return &AgentService{store: st, hub: hub}
}

func (s *AgentService) ListActiveCorporateContacts(ctx context.Context) ([]domain.CorporateContact, error) {
	return s.store.ListCorporateContacts(ctx, true)
}

func (s *AgentService) Enroll(ctx context.Context, in domain.EnrollInput) (domain.EnrollResult, error) {
	enrollTok := strings.TrimSpace(in.EnrollmentToken)
	if enrollTok == "" {
		return domain.EnrollResult{}, domain.ErrInvalidToken
	}

	deviceToken, err := auth.GenerateToken()
	if err != nil {
		return domain.EnrollResult{}, fmt.Errorf("generando token de dispositivo: %w", err)
	}

	enrollHash := auth.HashToken(enrollTok)
	deviceHash := auth.HashToken(deviceToken)

	var out domain.EnrollResult
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		groupID, err := tx.ConsumeEnrollmentToken(ctx, enrollHash)
		if err != nil {
			return err
		}

		deviceID, err := tx.UpsertDeviceOnEnroll(ctx, groupID, deviceHash, in)
		if err != nil {
			return err
		}

		pol, err := tx.GetGroupPolicy(ctx, groupID)
		if err != nil {
			return err
		}

		_ = tx.InsertDeviceAudit(ctx, deviceID, "device_enrolled", deviceID, in.RemoteIP, map[string]any{
			"groupId":       groupID,
			"model":         in.Model,
			"sdk":           in.SDK,
			"isDeviceOwner": in.IsDeviceOwner,
		})

		out = domain.EnrollResult{
			DeviceID:    deviceID,
			DeviceToken: deviceToken,
			GroupID:     groupID,
			PolicyHash:  pol.PolicyHash,
			Policy:      pol.Policy,
			ServerTime:  time.Now().UTC(),
		}
		return nil
	})
	if err == nil && s.hub != nil {
		// Cierra cualquier stream previo atado al token anterior
		s.hub.Disconnect(out.DeviceID, "reenrolled")
	}
	return out, err
}

func (s *AgentService) Checkin(ctx context.Context, dev domain.DeviceIdentity, in domain.CheckinInput) (domain.CheckinResult, error) {
	now := time.Now().UTC()
	var clockOffset *int
	if in.DeviceTimeUnix != nil && *in.DeviceTimeUnix > 0 {
		diff := int(now.Unix() - *in.DeviceTimeUnix)
		clockOffset = &diff
	}

	var out domain.CheckinResult
	err := s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.UpdateDeviceCheckin(ctx, dev.DeviceID, in, clockOffset); err != nil {
			return err
		}

		if in.Apps != nil {
			if err := tx.ReplaceDeviceApps(ctx, dev.DeviceID, in.Apps); err != nil {
				return err
			}
		}

		if len(in.CommandResults) > 0 {
			if err := tx.ApplyCommandResults(ctx, dev.DeviceID, in.CommandResults); err != nil {
				return err
			}
			if err := tx.PersistLocateCommandResults(ctx, dev.DeviceID, in.CommandResults); err != nil {
				return err
			}
		}

		pol, err := tx.GetGroupPolicy(ctx, dev.GroupID)
		if err != nil {
			return err
		}

		devIdentity, err := tx.GetDeviceCheckinIdentity(ctx, dev.DeviceID)
		if err != nil {
			return err
		}

		cmds, err := tx.DeliverPendingCommands(ctx, dev.DeviceID)
		if err != nil {
			return err
		}

		latestSyncID, latestContactsHash, err := tx.GetLatestContactsMeta(ctx)
		if err != nil {
			return err
		}

		out = domain.CheckinResult{
			ServerTime:           now,
			Mode:                 dev.Mode,
			DisplayName:          devIdentity.DisplayName,
			GroupName:            devIdentity.GroupName,
			AssignedUser:         devIdentity.AssignedUser,
			AssignedEmail:        devIdentity.AssignedEmail,
			PolicyHash:           pol.PolicyHash,
			ContactsSyncEnabled:  pol.SyncContacts,
			LatestContactsSyncID: latestSyncID,
			Commands:             cmds,
		}

		// Ahorra ancho de banda: solo envía el JSON de política si cambió respecto al hash aplicado
		if in.AppliedPolicyHash != pol.PolicyHash {
			out.Policy = pol.Policy
		}
		if pol.SyncContacts && latestContactsHash != "" && in.ContactsHash != latestContactsHash {
			out.ContactsSyncAvailable = true
		}
		return nil
	})
	if err == nil && s.hub != nil {
		s.hub.RecordCheckin(dev.DeviceID)
	}
	return out, err
}