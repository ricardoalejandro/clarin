package api

import "github.com/gofiber/fiber/v2/middleware/cors"

func browserCORSConfig(origins string) cors.Config {
	return cors.Config{
		AllowOrigins:     origins,
		AllowMethods:     "GET,POST,PUT,DELETE,OPTIONS,PATCH",
		AllowHeaders:     "Origin,Content-Type,Accept,Authorization,Upgrade,Connection,X-Clarin-Service-Proof,If-Match,X-Operation-Id,X-Chat-ID,X-Chat-Binding-Revision,X-Chat-Account-ID,X-Chat-User-ID,X-Chat-Session-Scope",
		ExposeHeaders:    "X-Content-Version,X-Clarin-Response",
		AllowCredentials: true,
	}
}
