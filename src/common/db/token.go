package db

import "time"

type UsedToken struct {
	Iat       int64  `gorm:"primaryKey;autoIncrement:false"`
	Guard     string `gorm:"primaryKey"`
	CreatedAt time.Time
}

func IsTokenUsed(iat int64, guard string) bool {
	var count int64
	DB.Model(&UsedToken{}).Where("iat = ? AND guard = ?", iat, guard).Count(&count)
	return count > 0
}

func MarkTokenUsed(iat int64, guard string) error {
	token := UsedToken{Iat: iat, Guard: guard, CreatedAt: time.Now()}
	return DB.Create(&token).Error
}
