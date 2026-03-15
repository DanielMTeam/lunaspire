package main

import (
	"log"
	"lunaspire/internal/auth"

	"github.com/joho/godotenv"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Fatal("error loading .env file")
	}
	auth.InitConfig()

	// routers...
}
