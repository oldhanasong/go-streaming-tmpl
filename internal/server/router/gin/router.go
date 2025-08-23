package gin

import (
	"github.com/gin-gonic/gin"
	"net/http"
)

func PreparedRouter(middlewares ...gin.HandlerFunc) http.Handler {
	r := gin.Default()

	for _, middleware := range middlewares {
		r.Use(middleware)
	}

	return r
}
