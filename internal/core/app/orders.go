package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/datatypes"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const orderLease = 10 * time.Minute

var errNoPermit = fmt.Errorf("%w: ответ без приёмки не отправляется", models.ErrInvalid)

func (a *App) LatestOrder(ctx context.Context, chatID int64) (models.Order, bool, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.Order{}, false, err
	}
	var found []models.Order
	if err := a.DB.WithContext(ctx).Where("chat_profile_id = ?", p.ID).Order("created_at DESC").Limit(1).Find(&found).Error; err != nil {
		return models.Order{}, false, fmt.Errorf("последний заказ: %w", err)
	}
	if len(found) == 0 {
		return models.Order{}, false, nil
	}
	return found[0], true, nil
}

func (a *App) RecentOrders(ctx context.Context, chatID int64, limit int) ([]models.Order, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return nil, err
	}
	var found []models.Order
	if err := a.DB.WithContext(ctx).Where("chat_profile_id = ?", p.ID).Order("created_at DESC").Limit(limit).Find(&found).Error; err != nil {
		return nil, fmt.Errorf("последние заказы: %w", err)
	}
	return found, nil
}

func (a *App) GetOrder(ctx context.Context, chatID int64, id uuid.UUID) (models.Order, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.Order{}, err
	}
	var order models.Order
	err = a.DB.WithContext(ctx).Where("id = ? AND chat_profile_id = ?", id, p.ID).Take(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return order, ErrNotFound
	}
	if err != nil {
		return order, fmt.Errorf("заказ: %w", err)
	}
	return order, nil
}

func (a *App) SaveOrder(ctx context.Context, chatID int64, in models.Order) (models.Order, error) {
	switch in.Status {
	case models.OrderOpen, models.OrderAnswered, models.OrderDropped:
	default:
		return models.Order{}, fmt.Errorf("%w: неизвестный статус заказа %q", models.ErrInvalid, in.Status)
	}
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.Order{}, err
	}
	if in.ChatProfileID != uuid.Nil && in.ChatProfileID != p.ID {
		return models.Order{}, fmt.Errorf("%w: заказ другого профиля", models.ErrInvalid)
	}
	in.ChatProfileID = p.ID
	in = withEmptyLists(in)
	now := time.Now().UTC()
	in.UpdatedAt = now
	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		previous, found, err := orderByID(tx, in.ID)
		if err != nil {
			return err
		}
		if found && previous.ChatProfileID != p.ID {
			return fmt.Errorf("%w: заказ принадлежит другому профилю", models.ErrInvalid)
		}
		if in.ID == uuid.Nil {
			in.ID = uuid.New()
		}
		in.CreatedAt = now
		if found {
			in.CreatedAt = previous.CreatedAt
		}
		in.Awaits = a.stillAwaited(ctx, p, in)
		if in.Status == models.OrderOpen {
			in.ClosedAt = nil
			if err := dropIdleOrders(tx, p.ID, in.ID, now); err != nil {
				return err
			}
		} else {
			in.NextAt = nil
			in.ClosedAt = &now
			if found && previous.Status == in.Status && previous.ClosedAt != nil {
				in.ClosedAt = previous.ClosedAt
			}
		}
		if in.NextAt != nil {
			next := in.NextAt.UTC()
			in.NextAt = &next
		}
		if found {
			return tx.Save(&in).Error
		}
		return tx.Create(&in).Error
	})
	if err != nil {
		if errors.Is(err, models.ErrInvalid) {
			return models.Order{}, err
		}
		return models.Order{}, fmt.Errorf("сохранение заказа: %w", err)
	}
	return in, nil
}

func orderByID(tx *gorm.DB, id uuid.UUID) (models.Order, bool, error) {
	var order models.Order
	if id == uuid.Nil {
		return order, false, nil
	}
	err := tx.Where("id = ?", id).Take(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return order, false, nil
	}
	if err != nil {
		return order, false, fmt.Errorf("заказ: %w", err)
	}
	return order, true, nil
}

func dropIdleOrders(tx *gorm.DB, profileID, keep uuid.UUID, now time.Time) error {
	err := tx.Model(&models.Order{}).
		Where("chat_profile_id = ? AND status = ? AND id <> ? AND next_at IS NULL", profileID, models.OrderOpen, keep).
		Updates(map[string]any{"status": models.OrderDropped, "next_at": nil, "closed_at": now, "updated_at": now}).Error
	if err != nil {
		return fmt.Errorf("закрытие прежних заказов: %w", err)
	}
	return nil
}

func withEmptyLists(o models.Order) models.Order {
	if o.Said == nil {
		o.Said = datatypes.JSONSlice[string]{}
	}
	if o.Needs == nil {
		o.Needs = datatypes.JSONSlice[models.OrderNeed]{}
	}
	if o.Calls == nil {
		o.Calls = datatypes.JSONSlice[models.ToolCall]{}
	}
	if o.Rejected == nil {
		o.Rejected = datatypes.JSONSlice[string]{}
	}
	if o.Attachments == nil {
		o.Attachments = datatypes.JSONSlice[string]{}
	}
	return o
}

func (a *App) requestDueOrders(ctx context.Context, p models.ChatProfile, now time.Time) {
	if a.Prod == nil {
		return
	}
	var due []models.Order
	err := a.DB.WithContext(ctx).
		Where("chat_profile_id = ? AND status = ? AND next_at <= ?", p.ID, models.OrderOpen, now.UTC()).
		Order("next_at").Find(&due).Error
	if err != nil {
		a.Log.Warn("выборка заказов к исполнению", zap.Error(err))
		return
	}
	for _, o := range due {
		if err := a.requestOrder(ctx, p, o, now); err != nil {
			a.Log.Warn("заказ не запрошен", zap.String("order_id", o.ID.String()), zap.Error(err))
		}
	}
}

func (a *App) requestOrder(ctx context.Context, p models.ChatProfile, o models.Order, now time.Time) error {
	b, err := json.Marshal(contracts.AgentRequest{
		CorrelationID: fmt.Sprintf("order:%s:%d", o.ID, o.Attempts),
		Kind:          models.KindOrder,
		Context:       map[string]any{"chat_id": p.ChatID, "order_id": o.ID.String()},
	})
	if err != nil {
		return fmt.Errorf("marshal agent request: %w", err)
	}
	if err := a.Prod.Send(kafkax.TopicAgentRequests, fmt.Sprint(p.ChatID), b); err != nil {
		return err
	}
	return a.DB.WithContext(ctx).Model(&models.Order{}).
		Where("id = ? AND status = ?", o.ID, models.OrderOpen).
		UpdateColumn("next_at", now.Add(orderLease).UTC()).Error
}

func (a *App) checkPermit(ctx context.Context, p models.ChatProfile, in models.OutgoingMessage) error {
	if in.RunID == nil || *in.RunID == uuid.Nil || !in.Permit.Covers(in.Text) {
		return errNoPermit
	}
	var owned int64
	err := a.DB.WithContext(ctx).Model(&models.Order{}).
		Where("id = ? AND chat_profile_id = ?", in.Permit.Order, p.ID).Count(&owned).Error
	if err != nil {
		return fmt.Errorf("заказ пропуска: %w", err)
	}
	if owned == 0 {
		return errNoPermit
	}
	return nil
}
