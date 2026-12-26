package db

import (
	"fmt"
	"log"

	"lunaspire/src/common/env"

	"github.com/jackc/pgx/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func (LunaspireCDN) TableName() string {
	return "lunaspire_cdn"
}

var DB *gorm.DB

func init() {
	host := env.Get("DB_HOST", "127.0.0.1")
	user := env.Get("DB_USER", "postgres")
	pass := env.Get("DB_PASS", "password")
	name := env.Get("DB_NAME", "lunaspire")
	port := env.Get("DB_PORT", "5432")
	ssl := env.Get("DB_SSL", "disable")

	dsnSystem := fmt.Sprintf("host=%s user=%s password=%s dbname=postgres port=%s sslmode=%s",
		host, user, pass, port, ssl)

	dbSystem, err := gorm.Open(postgres.Open(dsnSystem), &gorm.Config{})
	if err != nil {
		log.Fatalf("Failed to connect to system postgres: %v", err)
	}

	var exists int
	if err := dbSystem.Raw("SELECT 1 FROM pg_database WHERE datname = ?", name).Scan(&exists).Error; err != nil {
		log.Fatalf("Failed to check database existence: %v", err)
	}
	if exists == 0 {
		quotedName := pgx.Identifier{name}.Sanitize()
		if err := dbSystem.Exec(fmt.Sprintf("CREATE DATABASE %s", quotedName)).Error; err != nil {
			log.Fatalf("Failed to create database: %v", err)
		}
		fmt.Printf("Database %s created successfully\n", name)
	}

	sqlDB, err := dbSystem.DB()
	if err == nil {
		_ = sqlDB.Close()
	}

	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=%s",
		host, user, pass, name, port, ssl)

	DB, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("Database connection error: %v", err)
	}

	err = DB.AutoMigrate(&LunaspireCDN{}, &Notification{})
	if err != nil {
		log.Fatalf("Database migration error: %v", err)
	}

	fmt.Println("Database initialized")
}
