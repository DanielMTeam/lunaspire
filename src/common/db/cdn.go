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
	StoragePath      string         `gorm:"column:storage_path;index"`
	Filehash         string         `gorm:"column:filehash;index"`
	TokenFingerprint string         `gorm:"column:token_fingerprint;uniqueIndex"`
}

type DeleteResult struct {
	DeleteBlob  bool
	DeleteCache bool
	StoragePath string
	Filehash    string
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

	// unscoped so tokens from deleted uploads can't be replayed
	result := DB.Unscoped().Where("token_fingerprint = ?", fingerprint).First(&file)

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

// always insert a new row per upload; dedup happens on disk only
func CreateCDN(cdn *LunaspireCDN) (*LunaspireCDN, error) {
	if err := DB.Create(cdn).Error; err != nil {
		return nil, err
	}
	return cdn, nil
}

// soft-deletes one row and checks if the blob/cache still have live refs
func DeleteFile(id uint, reason string) (DeleteResult, error) {
	var res DeleteResult
	err := DB.Transaction(func(tx *gorm.DB) error {
		var target LunaspireCDN
		if txErr := tx.First(&target, id).Error; txErr != nil {
			return txErr
		}
		res.StoragePath = target.StoragePath
		res.Filehash = target.Filehash

		if txErr := tx.Model(&LunaspireCDN{}).
			Where("id = ?", target.ID).
			Update("delete_reason", reason).Error; txErr != nil {
			return txErr
		}

		if txErr := tx.Where("id = ?", target.ID).Delete(&LunaspireCDN{}).Error; txErr != nil {
			return txErr
		}

		var pathRefs int64
		if txErr := tx.Model(&LunaspireCDN{}).
			Where("storage_path = ?", res.StoragePath).
			Count(&pathRefs).Error; txErr != nil {
			return txErr
		}
		res.DeleteBlob = pathRefs == 0

		if target.Visibility == "public" {
			var publicRefs int64
			if txErr := tx.Model(&LunaspireCDN{}).
				Where("filehash = ? AND visibility = ?", res.Filehash, "public").
				Count(&publicRefs).Error; txErr != nil {
				return txErr
			}
			res.DeleteCache = publicRefs == 0
		}

		return nil
	})
	return res, err
}

func CountLiveRefsByStoragePath(storagePath string) (int64, error) {
	var count int64
	err := DB.Model(&LunaspireCDN{}).Where("storage_path = ?", storagePath).Count(&count).Error
	return count, err
}

func IncrementDNCount(id uint) error {
	result := DB.Model(&LunaspireCDN{}).Where("id = ?", id).
		Update("dn_count", gorm.Expr("dn_count + ?", 1))

	return result.Error
}
