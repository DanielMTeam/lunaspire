package db

import (
	"time"

	"gorm.io/gorm"
)

type LunaspireCDN struct {
	ID               uint           `gorm:"primaryKey"`
	DnCount          int            `gorm:"column:dn_count;default:0"`
	ObjectID         string         `gorm:"column:object_id;index"`
	UserID           string         `gorm:"column:user_id;index"`
	Mimetype         string         `gorm:"column:mimetype"`
	Size             int64          `gorm:"column:size"`
	OriginalName     string         `gorm:"column:original_name"`
	Visibility       string         `gorm:"column:visibility;default:private"`
	CreatedAt        time.Time      `gorm:"column:created_at"`
	DeletedAt        gorm.DeletedAt `gorm:"column:deleted_at;index"`
	DeleteReason     string         `gorm:"column:delete_reason"`
	StoragePath      string         `gorm:"column:storage_path"`
	Filehash         string         `gorm:"column:filehash"`
	TokenFingerprint string         `gorm:"column:token_fingerprint"`
}

func GetCDNByID(id uint) (*LunaspireCDN, error) {
	var file LunaspireCDN

	result := DB.First(&file, id)

	if result.Error != nil {
		return nil, result.Error
	}

	return &file, nil
}

func GetCDNUnscopedByID(id uint) (*LunaspireCDN, error) {
	var file LunaspireCDN

	result := DB.Unscoped().First(&file, id)
	if result.Error != nil {
		return nil, result.Error
	}
	return &file, nil
}

func GetCDNByIDs(ids []uint) ([]LunaspireCDN, error) {
	var files []LunaspireCDN

	result := DB.Find(&files, ids)

	if result.Error != nil {
		return nil, result.Error
	}

	return files, nil
}

func GetCDNUnscopedByField(column string, values interface{}) ([]LunaspireCDN, error) {
	var files []LunaspireCDN

	result := DB.Unscoped().Where(column+" IN ?", values).Find(&files)
	if result.Error != nil {
		return nil, result.Error
	}

	return files, nil
}

func GetCDNByFingerprint(fingerprint string) (*LunaspireCDN, error) {
	var file LunaspireCDN

	result := DB.Where("token_fingerprint = ?", fingerprint).First(&file)

	if result.Error != nil {
		return nil, result.Error
	}

	return &file, nil
}

func GetPublicCDNByHash(hash string) (*LunaspireCDN, error) {
	var file LunaspireCDN

	result := DB.Where("filehash = ? AND visibility = ?", hash, "public").First(&file)

	if result.Error != nil {
		return nil, result.Error
	}

	return &file, nil
}

func CreateCDN(cdn *LunaspireCDN) (*LunaspireCDN, error) {
	result := DB.Where(LunaspireCDN{Filehash: cdn.Filehash}).FirstOrCreate(cdn)

	if result.Error != nil {
		return nil, result.Error
	}

	return cdn, nil
}

func DeleteFile(id uint, reason string) error {
	var target LunaspireCDN
	if err := DB.Select("filehash").First(&target, id).Error; err != nil {
		return err
	}

	return DB.Transaction(func(tx *gorm.DB) error {
		err := tx.Model(&LunaspireCDN{}).
			Where("filehash = ?", target.Filehash).
			Update("delete_reason", reason).Error
		if err != nil {
			return err
		}

		err = tx.Where("filehash = ?", target.Filehash).Delete(&LunaspireCDN{}).Error

		return err
	})
}

func IncrementDNCount(id uint) error {
	result := DB.Model(&LunaspireCDN{}).Where("id = ?", id).
		Update("dn_count", gorm.Expr("dn_count + ?", 1))

	return result.Error
}
