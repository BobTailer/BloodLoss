package main

import (
	_ "BloodLoss/docs/swagger"
	"BloodLoss/internal/api"
)

// @title BloodLoss API
// @version 4.0
// @description REST API for blood loss surgical services
// @host localhost:8091
// @BasePath /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Enter: Bearer <JWT token>

func main() {
	api.StartServer()
}
