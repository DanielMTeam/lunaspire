package db

import (
	"encoding/json"
	"strconv"
	"time"

	"lunaspire/src/common/rdb"

	gdt "gorm.io/datatypes"
)

type Notification struct {
	ID        uint     `gorm:"primaryKey"`
	Title     string   `gorm:"size:255;not null"`
	Content   string   `gorm:"type:text;not null"`
	Meta      gdt.JSON `gorm:"type:jsonb"`
	UserId    int64    `gorm:"index"`
	ViewedAt  *int64   `gorm:"index"`
	CreatedAt int64    `gorm:"autoCreateTime"`
	UpdatedAt int64    `gorm:"autoCreateTime"`
}

func GetNotificationByID(id uint) (*Notification, error) {
	var notif Notification
	result := DB.First(&notif, id)
	if result.Error != nil {
		return nil, result.Error
	}
	return &notif, nil
}

func GetUserNotifications(userID int64, page int, pageSize int) ([]Notification, error) {
	var notifications []Notification

	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	offset := (page - 1) * pageSize

	result := DB.Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").
		Limit(pageSize).
		Offset(offset).
		Find(&notifications)

	if result.Error != nil {
		return nil, result.Error
	}

	return notifications, nil
}

func GetTotalNotifications(userID int64) (total int64, unread int64, err error) {
	err = DB.Model(&Notification{}).
		Where("user_id = ?", userID).
		Count(&total).Error

	if err != nil {
		return 0, 0, err
	}

	err = DB.Model(&Notification{}).
		Where("user_id = ? AND viewed_at IS NULL", userID).
		Count(&unread).Error
	if err != nil {
		return total, 0, err
	}

	return total, unread, nil
}

func CreateNotification(notif *Notification) (*Notification, error) {
	result := DB.Create(notif)
	if result.Error != nil {
		return nil, result.Error
	}

	payload, err := json.Marshal(notif)
	if err != nil {
		return notif, nil
	}

	userIDStr := strconv.FormatInt(notif.UserId, 10)

	err = rdb.SendNotification(userIDStr, string(payload))
	if err != nil {
		return notif, nil
	}

	return notif, nil
}

func MarkAsViewed(id uint) error {
	now := time.Now().Unix()
	result := DB.Model(&Notification{}).
		Where("id = ? AND viewed_at IS NULL", id).
		Update("viewed_at", now)

	return result.Error
}

func MarkAllAsViewed(userID int64) error {
	now := time.Now().Unix()
	result := DB.Model(&Notification{}).
		Where("user_id = ? AND viewed_at IS NULL", userID).
		Update("viewed_at", now)

	return result.Error
}
