package db

type DBRecord struct {
	ID	int64 `db:"id"`
	DNCount int64 `db:"dn_count"`
	ObjectID string `db:"object_id"`
	UserID string `db:"user_id"`
	FileHash string `db:"filehash"`
}

type Repository interface {
	CreateEntry(record *DBRecord) error
	GetByHash(hash string) (*DBRecord, error)
	IncrementDownload(hash string) error
}
