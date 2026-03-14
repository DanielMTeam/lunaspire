package main

import (
	"log"
	"github.com/joho/godotenv"
	"lunaspire/internal/cdn/auth"
)
func main() {
	if err := godotenv.Load(); err != nil {
		log.Fatal("error loading .env file")
	}
	auth.InitConfig()

	// routers...
}
